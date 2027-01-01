package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

const recoveryCodeBatch = 8

// parseAuthorizedKeyLine turns a pasted OpenSSH public key line into the
// public-key material stored for an account. It rejects private keys and
// malformed lines with messages safe to show in the TUI.
func parseAuthorizedKeyLine(line string) (store.KeyInput, error) {
	line = strings.ReplaceAll(line, "\r\n", "\n")
	line = strings.ReplaceAll(line, "\r", "\n")
	var first string
	for _, l := range strings.Split(line, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			first = l
			break
		}
	}
	if first == "" {
		return store.KeyInput{}, errors.New("paste an SSH public key first")
	}
	if strings.Contains(first, "PRIVATE KEY") {
		return store.KeyInput{}, errors.New("that's a private key — paste the public key from your .pub file instead")
	}
	pub, comment, _, rest, err := gossh.ParseAuthorizedKey([]byte(first))
	if err != nil {
		return store.KeyInput{}, errors.New("that doesn't look like an SSH public key — paste the line from your .pub file")
	}
	if strings.TrimSpace(string(rest)) != "" {
		return store.KeyInput{}, errors.New("paste one public key line")
	}
	comment = mail.SanitizeHeader(comment)
	if comment == "" {
		comment = "key"
	}
	if r := []rune(comment); len(r) > 80 {
		comment = strings.TrimSpace(string(r[:80]))
	}
	return store.KeyInput{
		Fingerprint: gossh.FingerprintSHA256(pub),
		PublicKey:   strings.TrimSpace(string(gossh.MarshalAuthorizedKey(pub))),
		KeyType:     pub.Type(),
		Comment:     comment,
	}, nil
}

func (b inboxBackend) AddKey(authorizedKey string) (tui.SSHKeyInfo, error) {
	k, err := parseAuthorizedKeyLine(authorizedKey)
	if err != nil {
		return tui.SSHKeyInfo{}, err
	}
	if ok, err := b.st.KeyBelongsTo(b.user.Username, k.Fingerprint); err != nil {
		return tui.SSHKeyInfo{}, errors.New("couldn't add that key right now — try again")
	} else if ok {
		return tui.SSHKeyInfo{}, errors.New("that key is already on your account")
	}
	now := time.Now()
	if err := b.st.AddKey(b.user.ID, k, now); err != nil {
		if errors.Is(err, store.ErrKeyExists) {
			return tui.SSHKeyInfo{}, errors.New("that key is already registered on another account")
		}
		return tui.SSHKeyInfo{}, errors.New("couldn't add that key right now — try again")
	}
	label := k.Comment
	if label == "" {
		label = "key"
	}
	b.logEvent("key_added", fmt.Sprintf("added %s key %s (%s)", keyTypeLabel(k.KeyType), k.Fingerprint, label))
	return tui.SSHKeyInfo{
		Label:       k.Comment,
		Type:        keyTypeLabel(k.KeyType),
		Fingerprint: k.Fingerprint,
		Added:       now,
		Current:     k.Fingerprint == b.sessionFP,
	}, nil
}

func (b inboxBackend) RemoveKey(keyID string) error {
	id, err := strconv.ParseInt(keyID, 10, 64)
	if err != nil {
		return errors.New("that key is already gone — try :keys again")
	}
	detail := "removed an SSH key"
	fingerprint := ""
	if keys, err := b.st.ListKeys(b.user.ID); err == nil {
		for _, k := range keys {
			if k.ID != id {
				continue
			}
			label := k.Comment
			if label == "" {
				label = "key"
			}
			fingerprint = k.Fingerprint
			detail = fmt.Sprintf("removed %s key %s (%s)", keyTypeLabel(k.KeyType), k.Fingerprint, label)
			break
		}
	}
	err = b.st.RemoveKey(b.user.ID, id)
	switch {
	case errors.Is(err, store.ErrLastKey):
		return errors.New("you can't remove the last key on your account — add another key first")
	case errors.Is(err, store.ErrNotFound):
		return errors.New("that key is already gone — try :keys again")
	case err != nil:
		return errors.New("couldn't remove that key right now — try again")
	}
	if b.presence != nil && fingerprint != "" {
		b.presence.RevokeByFingerprintExcept(fingerprint, b.sessionID)
	}
	b.logEvent("key_removed", detail)
	return nil
}

func (b inboxBackend) RenameKey(keyID, label string) error {
	id, err := strconv.ParseInt(keyID, 10, 64)
	if err != nil {
		return errors.New("that key is already gone — try :keys again")
	}
	label = mail.SanitizeHeader(label)
	if label == "" {
		return errors.New("give the key a name first")
	}
	if r := []rune(label); len(r) > 40 {
		label = strings.TrimSpace(string(r[:40]))
	}
	fp := ""
	if keys, err := b.st.ListKeys(b.user.ID); err == nil {
		for _, k := range keys {
			if k.ID == id {
				fp = k.Fingerprint
				break
			}
		}
	}
	err = b.st.UpdateKeyComment(b.user.ID, id, label)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return errors.New("that key is already gone — try :keys again")
	case err != nil:
		return errors.New("couldn't rename that key right now — try again")
	}
	detail := "renamed key to " + label
	if fp != "" {
		detail = fmt.Sprintf("renamed key %s to %q", fp, label)
	}
	b.logEvent("key_relabeled", detail)
	return nil
}

func (b inboxBackend) RecoveryCodeCount() (int, error) {
	return b.st.RecoveryCodeCount(b.user.ID)
}

func (b inboxBackend) GenerateRecoveryCodes() ([]string, error) {
	codes := make([]string, 0, recoveryCodeBatch)
	seen := make(map[string]struct{}, recoveryCodeBatch)
	for len(codes) < recoveryCodeBatch {
		code, err := mail.MintRecoveryCode(rand.Reader)
		if err != nil {
			return nil, errors.New("couldn't generate recovery codes right now — try again")
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}
	if err := b.st.ReplaceRecoveryCodes(b.user.ID, b.user.ID, codes, time.Now()); err != nil {
		return nil, errors.New("couldn't generate recovery codes right now — try again")
	}
	b.logEvent("recovery_generated", fmt.Sprintf("generated %d one-time recovery codes (previous unused codes revoked)", len(codes)))
	return codes, nil
}

func (b inboxBackend) MintRecoveryFor(username string) (string, error) {
	if !b.user.IsOwner {
		return "", tui.ErrOwnerOnly
	}
	username = mail.NormalizeUsername(username)
	if err := mail.ValidateUsername(username); err != nil {
		return "", errors.New("that doesn't look like a username — check the spelling")
	}
	target, err := b.st.UserByUsername(username)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "", fmt.Errorf("no account named %s — check the spelling", username)
	case err != nil:
		return "", errors.New("couldn't mint a recovery code right now — try again")
	}
	for attempt := 0; attempt < 5; attempt++ {
		code, err := mail.MintRecoveryCode(rand.Reader)
		if err != nil {
			return "", errors.New("couldn't mint a recovery code right now — try again")
		}
		err = b.st.AddRecoveryCode(target.ID, b.user.ID, code, time.Now())
		if err == nil {
			b.logEventFor(target.ID, "recovery_minted", "owner minted a one-time recovery code")
			b.logEvent("recovery_minted_for", "minted a one-time recovery code for "+target.Username)
			return code, nil
		}
		if errors.Is(err, store.ErrRecoveryCollide) {
			continue
		}
		return "", errors.New("couldn't mint a recovery code right now — try again")
	}
	return "", errors.New("couldn't mint a recovery code right now — try again")
}

func (b inboxBackend) ListUsers() ([]tui.UserInfo, error) {
	if !b.user.IsOwner {
		return nil, tui.ErrOwnerOnly
	}
	users, err := b.st.ListUsers()
	if err != nil {
		return nil, errors.New("couldn't list accounts right now — try again")
	}
	out := make([]tui.UserInfo, 0, len(users))
	for _, u := range users {
		out = append(out, tui.UserInfo{
			Username:      u.Username,
			IsOwner:       u.IsOwner,
			CreatedAt:     u.CreatedAt,
			KeyCount:      u.KeyCount,
			RecoveryCount: u.RecoveryCount,
		})
	}
	return out, nil
}

const (
	maxDisplayNameRunes = 80
	maxSignatureRunes   = 500
	maxTimezoneRunes    = 64
)

func (b inboxBackend) Settings() (tui.SettingsInfo, error) {
	s, err := b.st.GetUserSettings(b.user.ID)
	if err != nil {
		return tui.SettingsInfo{}, errors.New("couldn't load account settings right now — try again")
	}
	theme := s.Theme
	if theme == "" {
		theme = "auto"
	}
	return tui.SettingsInfo{DisplayName: s.DisplayName, Signature: s.Signature, Timezone: s.Timezone, Theme: theme, NotificationsOff: s.NotificationsOff, DirectoryHidden: s.DirectoryHidden}, nil
}

func (b inboxBackend) SaveSettings(info tui.SettingsInfo) error {
	name := mail.SanitizeHeader(info.DisplayName)
	if r := []rune(name); len(r) > maxDisplayNameRunes {
		return errors.New("display name is too long — keep it to 80 characters")
	}
	sig := mail.SanitizeHeader(info.Signature)
	if r := []rune(sig); len(r) > maxSignatureRunes {
		return errors.New("signature is too long — keep it to 500 characters")
	}
	tz := strings.TrimSpace(info.Timezone)
	if r := []rune(tz); len(r) > maxTimezoneRunes {
		return errors.New("timezone name is too long — use an IANA name like America/Chicago")
	}
	if tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return errors.New("unknown timezone — use an IANA name like America/Chicago")
		}
	}
	theme := strings.ToLower(strings.TrimSpace(info.Theme))
	if theme == "" {
		theme = "auto"
	}
	switch theme {
	case "auto", "dark", "light":
	default:
		return errors.New("theme must be auto, dark, or light")
	}
	if err := b.st.UpdateUserSettings(b.user.ID, store.UserSettings{DisplayName: name, Signature: sig, Timezone: tz, Theme: theme, NotificationsOff: info.NotificationsOff, DirectoryHidden: info.DirectoryHidden}); err != nil {
		return errors.New("couldn't save account settings right now — try again")
	}
	b.logEvent("settings_changed", "updated display name, signature, timezone, theme, notifications, and directory visibility")
	return nil
}

func (b inboxBackend) DeleteAccount(confirm string) error {
	if strings.ToLower(strings.TrimSpace(confirm)) != b.user.Username {
		return errors.New("type your username exactly to confirm deletion")
	}
	err := b.st.DeleteUser(b.user.ID)
	switch {
	case errors.Is(err, store.ErrOwnerDelete):
		return errors.New("the owner account can't be deleted from the TUI")
	case errors.Is(err, store.ErrNotFound):
		return errors.New("that account is already gone")
	case err != nil:
		return errors.New("couldn't delete your account right now — try again")
	}
	if b.presence != nil {
		b.presence.RevokeUserExcept(b.user.Username, b.sessionID)
	}
	return nil
}

func (b inboxBackend) Activity() ([]tui.ActivityInfo, error) {
	events, err := b.st.ListAccountEvents(b.user.ID, 50)
	if err != nil {
		return nil, errors.New("couldn't load account activity right now — try again")
	}
	out := make([]tui.ActivityInfo, 0, len(events))
	for _, e := range events {
		out = append(out, tui.ActivityInfo{
			Kind:   e.Kind,
			Detail: e.Detail,
			Actor:  e.Actor,
			At:     e.CreatedAt,
		})
	}
	return out, nil
}

func (b inboxBackend) logEvent(kind, detail string) {
	b.logEventFor(b.user.ID, kind, detail)
}

func (b inboxBackend) logEventFor(userID int64, kind, detail string) {
	if err := b.st.AddAccountEvent(userID, kind, detail, b.user.Username, time.Now()); err != nil {
		slog.Default().Error("record account event", "user", b.user.Username, "kind", kind, "err", err)
	}
}

// recoverBackend implements tui.RecoverBackend for recover@ sessions.
type recoverBackend struct {
	st       *store.Store
	cfg      config.Config
	key      store.KeyInput
	presence *presence.Registry
}

func (b recoverBackend) KeyInfo() (keyType, fingerprint string) {
	return b.key.KeyType, b.key.Fingerprint
}

func (b recoverBackend) Domain() string { return b.cfg.Domain }

func (b recoverBackend) Port() string { return sshPortFromAddr(b.cfg.SSHAddr) }

func (b recoverBackend) CheckRecoverUsername(username string) error {
	username = mail.NormalizeUsername(username)
	if username == "" {
		return errors.New("enter your username")
	}
	if err := mail.ValidateUsername(username); err != nil {
		return errors.New("that doesn't look like a username — check the spelling")
	}
	return nil
}

func (b recoverBackend) Recover(username, code string) (tui.Account, error) {
	username = mail.NormalizeUsername(username)
	code = mail.NormalizeRecoveryCode(code)
	if err := mail.ValidateRecoveryCode(code); err != nil {
		return tui.Account{}, errors.New("that doesn't look like a recovery code — format is XXXX-XXXX-XXXX")
	}
	u, err := b.st.RedeemRecoveryCode(username, code, b.key, time.Now())
	switch {
	case err == nil:
		if b.presence != nil {
			b.presence.RevokeUserExcept(u.Username, "")
		}
		return tui.Account{Username: u.Username, Email: u.Username + "@" + b.cfg.Domain}, nil
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrRecoveryInvalid):
		return tui.Account{}, errors.New("that username or recovery code isn't valid — check both and try again")
	case errors.Is(err, store.ErrRecoveryUsed):
		return tui.Account{}, errors.New("that recovery code has already been used — ask the owner for a new one")
	case errors.Is(err, store.ErrKeyExists):
		return tui.Account{}, errors.New("this SSH key is already on an account — connect with a different key")
	default:
		return tui.Account{}, errors.New("couldn't recover the account right now — try again")
	}
}
