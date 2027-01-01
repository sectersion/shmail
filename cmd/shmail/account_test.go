package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

func testAuthorizedKey(t *testing.T, comment string) (gossh.Signer, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	line := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey())))
	if comment != "" {
		line += " " + comment
	}
	return signer, line
}

func TestParseAuthorizedKeyLine(t *testing.T) {
	signer, line := testAuthorizedKey(t, "laptop@test")
	k, err := parseAuthorizedKeyLine("  " + line + "\n")
	if err != nil {
		t.Fatalf("parseAuthorizedKeyLine: %v", err)
	}
	if k.Fingerprint != gossh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatalf("fingerprint = %q", k.Fingerprint)
	}
	if k.KeyType != signer.PublicKey().Type() || k.Comment != "laptop@test" {
		t.Fatalf("key input = %+v", k)
	}

	if _, err := parseAuthorizedKeyLine(""); err == nil {
		t.Fatal("empty key line should fail")
	}
	if _, err := parseAuthorizedKeyLine("not a key"); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Fatalf("malformed key line error = %v", err)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	block, err := gossh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	privatePEM := string(pem.EncodeToMemory(block))
	if _, err := parseAuthorizedKeyLine(privatePEM); err == nil || !strings.Contains(err.Error(), "private key") {
		t.Fatalf("private key error = %v", err)
	}
}

func TestBackendKeyManagement(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	keys, err := b.Keys()
	if err != nil || len(keys) != 1 || keys[0].ID == "" {
		t.Fatalf("initial Keys = %+v, %v", keys, err)
	}
	if err := b.RemoveKey(keys[0].ID); err == nil || !strings.Contains(err.Error(), "last key") {
		t.Fatalf("RemoveKey(last) = %v, want last-key error", err)
	}

	signer, line := testAuthorizedKey(t, "backup@laptop")
	added, err := b.AddKey(line)
	if err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	fp := gossh.FingerprintSHA256(signer.PublicKey())
	if added.Fingerprint != fp || added.Label != "backup@laptop" || added.Type != "ed25519" {
		t.Fatalf("added = %+v", added)
	}
	if _, err := b.AddKey(line); err == nil || !strings.Contains(err.Error(), "already on your account") {
		t.Fatalf("duplicate AddKey = %v", err)
	}
	if _, err := b.AddKey("ssh-ed25519 nope"); err == nil {
		t.Fatal("malformed AddKey should fail")
	}

	keys, err = b.Keys()
	if err != nil || len(keys) != 2 {
		t.Fatalf("Keys after add = %+v, %v", keys, err)
	}
	var backup tui.SSHKeyInfo
	for _, k := range keys {
		if k.Fingerprint == fp {
			backup = k
		}
	}
	if backup.ID == "" {
		t.Fatal("backup key has no id")
	}
	if err := b.RenameKey(backup.ID, "yubikey"); err != nil {
		t.Fatalf("RenameKey: %v", err)
	}
	keys, _ = b.Keys()
	for _, k := range keys {
		if k.Fingerprint == fp && k.Label != "yubikey" {
			t.Fatalf("renamed label = %q, want yubikey", k.Label)
		}
	}
	if err := b.RenameKey("9999", "ghost"); err == nil {
		t.Fatal("RenameKey missing key should fail")
	}

	var original tui.SSHKeyInfo
	for _, k := range keys {
		if k.Fingerprint == "SHA256:owner" {
			original = k
		}
	}
	if err := b.RemoveKey(original.ID); err != nil {
		t.Fatalf("RemoveKey with backup: %v", err)
	}
	keys, _ = b.Keys()
	if len(keys) != 1 || keys[0].Fingerprint != fp {
		t.Fatalf("Keys after remove = %+v", keys)
	}
	if err := b.RemoveKey(original.ID); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("RemoveKey gone = %v", err)
	}

	// Touch last-used is reflected by Keys().
	usedAt := time.Now().Add(-time.Minute)
	if err := st.TouchKeyLastUsed("oliver", fp, usedAt); err != nil {
		t.Fatalf("TouchKeyLastUsed: %v", err)
	}
	keys, _ = b.Keys()
	if keys[0].LastUsed.IsZero() {
		t.Fatal("LastUsed not populated in Keys()")
	}
}

func TestOwnerBootstrapRequiresLoopback(t *testing.T) {
	cfg := testConfig(t)
	st, err := store.Open(cfg.DB)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	remote := registerBackend{st: st, cfg: cfg, remote: "203.0.113.5:2222"}
	if err := remote.CheckInvite(""); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Fatalf("remote bootstrap CheckInvite = %v", err)
	}
	if err := remote.CheckUsername("", cfg.Owner); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Fatalf("remote bootstrap CheckUsername = %v", err)
	}
	if _, err := remote.Register("", cfg.Owner); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Fatalf("remote bootstrap Register = %v", err)
	}
	local := registerBackend{st: st, cfg: cfg, remote: "127.0.0.1:2222"}
	if err := local.CheckInvite(""); err != nil {
		t.Fatalf("loopback bootstrap CheckInvite = %v", err)
	}
}

func TestRemoveKeyRevokesMatchingSessions(t *testing.T) {
	_, _, b := newOutboundBackend(t, nil, "")
	signer, line := testAuthorizedKey(t, "backup@laptop")
	if _, err := b.AddKey(line); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	keys, err := b.Keys()
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	keyID := ""
	for _, k := range keys {
		if k.Fingerprint == gossh.FingerprintSHA256(signer.PublicKey()) {
			keyID = k.ID
		}
	}
	if keyID == "" {
		t.Fatalf("added key missing from Keys: %+v", keys)
	}
	reg := presence.New(time.Minute)
	b.presence = reg
	b.sessionID = reg.Add("oliver", "SHA256:owner", "127.0.0.1:1")
	backupSession := reg.Add("oliver", gossh.FingerprintSHA256(signer.PublicKey()), "203.0.113.9:2")
	revoked := false
	reg.SetRevoke(backupSession, func() { revoked = true })
	currentRevoked := false
	reg.SetRevoke(b.sessionID, func() { currentRevoked = true })
	if err := b.RemoveKey(keyID); err != nil {
		t.Fatalf("RemoveKey: %v", err)
	}
	if !revoked || currentRevoked {
		t.Fatalf("revoked=%v currentRevoked=%v, want backup only", revoked, currentRevoked)
	}
	if got := reg.UserStatus("oliver"); got.Sessions != 1 {
		t.Fatalf("remaining sessions = %d, want 1", got.Sessions)
	}
}

func TestBackendRecoveryAndAdmin(t *testing.T) {
	cfg, st, b := newOutboundBackend(t, nil, "")
	now := time.Now()

	codes, err := b.GenerateRecoveryCodes()
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if len(codes) != 8 {
		t.Fatalf("generated %d codes, want 8", len(codes))
	}
	for _, c := range codes {
		if err := mail.ValidateRecoveryCode(c); err != nil {
			t.Fatalf("generated invalid code %q: %v", c, err)
		}
	}
	if n, err := b.RecoveryCodeCount(); err != nil || n != 8 {
		t.Fatalf("RecoveryCodeCount = %d, %v", n, err)
	}
	if _, err := b.GenerateRecoveryCodes(); err != nil {
		t.Fatalf("second GenerateRecoveryCodes: %v", err)
	}
	if n, _ := b.RecoveryCodeCount(); n != 8 {
		t.Fatalf("count after replace = %d, want 8", n)
	}

	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	if err := st.AddKey(maya.ID, testKeyInput("SHA256:maya-existing"), now); err != nil {
		t.Fatalf("AddKey maya: %v", err)
	}

	code, err := b.MintRecoveryFor("maya")
	if err != nil {
		t.Fatalf("MintRecoveryFor: %v", err)
	}
	if err := mail.ValidateRecoveryCode(code); err != nil {
		t.Fatalf("minted admin code invalid: %v", err)
	}
	if n, _ := st.RecoveryCodeCount(maya.ID); n != 1 {
		t.Fatalf("maya recovery count = %d, want 1", n)
	}
	if _, err := b.MintRecoveryFor("nobody"); err == nil || !strings.Contains(err.Error(), "no account named") {
		t.Fatalf("MintRecoveryFor missing = %v", err)
	}
	if _, err := b.MintRecoveryFor("recover"); err == nil || !strings.Contains(err.Error(), "username") {
		t.Fatalf("MintRecoveryFor reserved = %v", err)
	}

	users, err := b.ListUsers()
	if err != nil || len(users) != 2 {
		t.Fatalf("ListUsers = %+v, %v", users, err)
	}
	if users[0].Username != "oliver" || !users[0].IsOwner || users[1].Username != "maya" || users[1].RecoveryCount != 1 {
		t.Fatalf("users = %+v", users)
	}

	nonOwner := b
	nonOwner.user = maya
	if _, err := nonOwner.MintRecoveryFor("oliver"); !errors.Is(err, tui.ErrOwnerOnly) {
		t.Fatalf("non-owner MintRecoveryFor = %v, want ErrOwnerOnly", err)
	}
	if _, err := nonOwner.ListUsers(); !errors.Is(err, tui.ErrOwnerOnly) {
		t.Fatalf("non-owner ListUsers = %v, want ErrOwnerOnly", err)
	}

	newSigner, _ := testAuthorizedKey(t, "new@laptop")
	reg := presence.New(time.Minute)
	oldSession := reg.Add("maya", "SHA256:old", "203.0.113.7:2200")
	oldRevoked := false
	reg.SetRevoke(oldSession, func() { oldRevoked = true })
	rb := recoverBackend{st: st, cfg: cfg, key: keyInputFromSSH(newSigner.PublicKey()), presence: reg}
	if err := rb.CheckRecoverUsername("maya"); err != nil {
		t.Fatalf("CheckRecoverUsername maya: %v", err)
	}
	if err := rb.CheckRecoverUsername("nobody"); err != nil {
		t.Fatalf("CheckRecoverUsername should not reveal missing accounts: %v", err)
	}
	if _, err := rb.Recover("nobody", "AAAA-2222-3333"); err == nil || !strings.Contains(err.Error(), "isn't valid") {
		t.Fatalf("Recover missing account = %v", err)
	}
	if err := rb.CheckRecoverUsername("bad name"); err == nil {
		t.Fatal("CheckRecoverUsername invalid should fail")
	}
	if _, err := rb.Recover("maya", "not-a-code"); err == nil || !strings.Contains(err.Error(), "XXXX-XXXX-XXXX") {
		t.Fatalf("Recover malformed = %v", err)
	}
	if _, err := rb.Recover("maya", "ZZZZ-2222-3333"); err == nil || !strings.Contains(err.Error(), "isn't valid") {
		t.Fatalf("Recover invalid = %v", err)
	}
	acct, err := rb.Recover("maya", code)
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if acct.Username != "maya" || acct.Email != "maya@"+cfg.Domain {
		t.Fatalf("recovered account = %+v", acct)
	}
	if !oldRevoked || reg.UserStatus("maya").Sessions != 0 {
		t.Fatalf("recovery did not revoke existing sessions: revoked=%v status=%+v", oldRevoked, reg.UserStatus("maya"))
	}
	fp := gossh.FingerprintSHA256(newSigner.PublicKey())
	if ok, _ := st.KeyBelongsTo("maya", fp); !ok {
		t.Fatal("recovered key was not enrolled on maya")
	}
	if _, err := rb.Recover("maya", code); err == nil || !strings.Contains(err.Error(), "already been used") {
		t.Fatalf("Reused Recover = %v", err)
	}
}

func TestLoginUpdatesKeyLastUsed(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	before := time.Now().Add(-time.Second)
	sess := dialSession(t, addr, cfg.Owner, signer)
	sess.waitFor("Inbox is empty")
	sess.send("\x03")
	sess.waitExit()

	keys, err := st.ListKeys(owner.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("ListKeys = %+v, %v", keys, err)
	}
	if keys[0].LastUsedAt == nil || keys[0].LastUsedAt.Before(before) {
		t.Fatalf("LastUsedAt = %v, want at/after %v", keys[0].LastUsedAt, before)
	}
}

func TestRegisterBackendValidatesUsername(t *testing.T) {
	_, st, _ := newOutboundBackend(t, nil, "")
	cfg := testConfig(t)
	rb := registerBackend{st: st, cfg: cfg, key: testKeyInput("SHA256:new")}
	for _, bad := range []string{"recover", "register", "admin", "a!", ""} {
		if err := rb.CheckUsername("SH-ABCD-EFGH", bad); err == nil {
			t.Errorf("CheckUsername(%q) should fail", bad)
		}
		if _, err := rb.Register("SH-ABCD-EFGH", bad); err == nil {
			t.Errorf("Register(%q) should fail", bad)
		}
	}
}

func TestBackendSetThreadUnreadScopesUser(t *testing.T) {
	cfg, st, b := newOutboundBackend(t, nil, "")
	now := time.Now()
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	th, err := st.InsertThread(maya.ID, "maya only", []string{"maya@shmail.test"}, now)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	if err := b.SetThreadUnread(strconv.FormatInt(th.ID, 10), false); err == nil {
		t.Fatal("owner should not be able to mutate another user's thread")
	}
	mb := b
	mb.user = maya
	if err := mb.SetThreadUnread(strconv.FormatInt(th.ID, 10), false); err != nil {
		t.Fatalf("maya SetThreadUnread: %v", err)
	}
	_ = cfg
}

func TestSpamTrainingIgnoresOutboundMessages(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	now := time.Now()
	_, th, err := st.InsertInbound(store.InboundRequest{
		UserID: b.user.ID, ResendID: "spam_train_1", FromName: "Spammer", FromAddr: "spam@evil.example",
		ToAddrs: []string{"oliver@shmail.test"}, Subject: "claim your prize",
		BodyText: "claim your prize", ReceivedAt: now, IsSpam: true, SpamScore: 90,
	})
	if err != nil {
		t.Fatalf("InsertInbound: %v", err)
	}
	if _, err := st.InsertMessage(store.Message{
		ThreadID: th.ID, UserID: b.user.ID, Direction: "out", FromName: "oliver", FromAddr: "oliver@shmail.test",
		ToAddrs: []string{"spam@evil.example"}, Subject: "Re: claim your prize",
		BodyText: "ownspecialword reply", CreatedAt: now.Add(time.Minute), Status: "sent",
	}); err != nil {
		t.Fatalf("InsertMessage outbound: %v", err)
	}
	if err := b.SetThreadSpam(strconv.FormatInt(th.ID, 10), true); err != nil {
		t.Fatalf("SetThreadSpam: %v", err)
	}
	model, err := st.SpamModel(b.user.ID)
	if err != nil {
		t.Fatalf("SpamModel: %v", err)
	}
	if _, ok := model.Tokens["ownspecialword"]; ok {
		t.Fatal("outbound message tokens must not train the spam classifier")
	}
	if _, ok := model.Tokens["claim"]; !ok {
		t.Fatal("inbound spam tokens should be trained")
	}
}

func TestBackendRecordsAccountActivity(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	_, line := testAuthorizedKey(t, "backup@laptop")
	added, err := b.AddKey(line)
	if err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	keys, err := b.Keys()
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	for _, k := range keys {
		if k.Fingerprint == added.Fingerprint {
			added.ID = k.ID
		}
	}
	if added.ID == "" {
		t.Fatal("added key has no id")
	}
	if err := b.RenameKey(added.ID, "backup"); err != nil {
		t.Fatalf("RenameKey: %v", err)
	}
	if _, err := b.GenerateRecoveryCodes(); err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{DisplayName: "Oliver Bigbee", Signature: "Sent from shmail"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	maya, err := st.CreateUser("maya", false, time.Now())
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := b.MintRecoveryFor("maya"); err != nil {
		t.Fatalf("MintRecoveryFor: %v", err)
	}
	if err := b.RemoveKey(added.ID); err != nil {
		t.Fatalf("RemoveKey: %v", err)
	}

	events, err := b.Activity()
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	wantKinds := []string{
		"key_removed", "recovery_minted_for", "settings_changed",
		"recovery_generated", "key_relabeled", "key_added", "account_created",
	}
	if len(events) != len(wantKinds) {
		t.Fatalf("activity events = %+v", events)
	}
	for i, want := range wantKinds {
		if events[i].Kind != want {
			t.Fatalf("event %d kind = %q, want %q (%+v)", i, events[i].Kind, want, events)
		}
	}
	if !strings.Contains(events[0].Detail, added.Fingerprint) || !strings.Contains(events[0].Detail, "backup") {
		t.Fatalf("key_removed detail = %q", events[0].Detail)
	}
	if !strings.Contains(events[3].Detail, "8 one-time recovery codes") {
		t.Fatalf("recovery_generated detail = %q", events[3].Detail)
	}
	if events[5].Detail == "" || !strings.Contains(events[5].Detail, "backup@laptop") {
		t.Fatalf("key_added detail = %q", events[5].Detail)
	}

	mayaEvents, err := st.ListAccountEvents(maya.ID, 10)
	if err != nil || len(mayaEvents) != 1 {
		t.Fatalf("maya events = %+v, %v", mayaEvents, err)
	}
	if mayaEvents[0].Kind != "recovery_minted" || mayaEvents[0].Actor != b.user.Username {
		t.Fatalf("maya minted event = %+v", mayaEvents[0])
	}
}

func TestBackendDeleteAccount(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if err := b.DeleteAccount("oliver"); err == nil || !strings.Contains(err.Error(), "owner account") {
		t.Fatalf("owner DeleteAccount = %v, want owner error", err)
	}
	if _, err := st.UserByUsername("oliver"); err != nil {
		t.Fatalf("owner should remain: %v", err)
	}

	now := time.Now()
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := st.AddKey(maya.ID, testKeyInput("SHA256:maya"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	mb := b
	mb.user = maya
	if err := mb.DeleteAccount("oliver"); err == nil || !strings.Contains(err.Error(), "username") {
		t.Fatalf("wrong confirmation = %v, want username error", err)
	}
	if _, err := st.UserByUsername("maya"); err != nil {
		t.Fatalf("maya should remain after wrong confirmation: %v", err)
	}
	if err := mb.DeleteAccount("Maya"); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if _, err := st.UserByUsername("maya"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("maya after delete = %v, want ErrNotFound", err)
	}
	if _, err := st.UserByUsername("oliver"); err != nil {
		t.Fatalf("owner after maya delete: %v", err)
	}
}

func TestSessionRecordsLoginActivity(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	signer, fp := newClientKey(t)
	now := time.Now()
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, store.KeyInput{
		Fingerprint: fp,
		PublicKey:   strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey()))),
		KeyType:     signer.PublicKey().Type(),
	}, now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	s := dialSession(t, addr, cfg.Owner, signer)
	s.waitFor("Inbox is empty")
	s.send("\x03")
	s.waitExit()

	events, err := st.ListAccountEvents(owner.ID, 10)
	if err != nil {
		t.Fatalf("ListAccountEvents: %v", err)
	}
	found := false
	for _, e := range events {
		if e.Kind == "login" && e.Actor == cfg.Owner && strings.Contains(e.Detail, shortFingerprint(fp)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("login event missing from %+v", events)
	}
}

func TestRecoverSessionEndToEnd(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput("SHA256:owner"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := st.AddKey(maya.ID, testKeyInput("SHA256:maya-old"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	code, err := mail.MintRecoveryCode(rand.Reader)
	if err != nil {
		t.Fatalf("MintRecoveryCode: %v", err)
	}
	if err := st.AddRecoveryCode(maya.ID, owner.ID, code, now); err != nil {
		t.Fatalf("AddRecoveryCode: %v", err)
	}

	newSigner, newFP := newClientKey(t)
	sess := dialSession(t, addr, "recover", newSigner)
	sess.waitFor("Recover your account")
	sess.send("maya\r")
	sess.waitFor("Enter a recovery code")
	sess.send(code + "\r")
	sess.waitFor("Account recovered")
	if ok, err := st.KeyBelongsTo("maya", newFP); err != nil || !ok {
		t.Fatalf("recovered key enrolled = %v, %v", ok, err)
	}
	if n, _ := st.RecoveryCodeCount(maya.ID); n != 0 {
		t.Fatalf("recovery code count after redeem = %d, want 0", n)
	}
	sess.send("\r")
	sess.waitExit()
}
