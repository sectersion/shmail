package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

// inboxBackend implements tui.InboxBackend on top of the SQLite store.
type inboxBackend struct {
	st        *store.Store
	user      store.User
	cfg       config.Config
	sessionFP string
}

func (b inboxBackend) email() string { return b.user.Username + "@" + b.cfg.Domain }

func (b inboxBackend) LoadThreads(query string) ([]tui.Thread, error) {
	threads, err := b.st.SearchThreads(b.user.ID, query)
	if err != nil {
		return nil, err
	}
	msgs, err := b.st.ListUserMessages(b.user.ID)
	if err != nil {
		return nil, err
	}
	byThread := make(map[int64][]store.Message, len(threads))
	for _, m := range msgs {
		byThread[m.ThreadID] = append(byThread[m.ThreadID], m)
	}
	now := time.Now()
	out := make([]tui.Thread, 0, len(threads))
	for _, th := range threads {
		smsgs := byThread[th.ID]
		if len(smsgs) == 0 {
			continue
		}
		ut := tui.Thread{
			ID:      strconv.FormatInt(th.ID, 10),
			Subject: th.Subject,
			Time:    tui.FormatListTime(th.LastMessageAt, now),
			Unread:  th.UnreadCount > 0,
		}
		sent := true
		for _, m := range smsgs {
			if m.Direction == "in" {
				sent = false
				break
			}
		}
		if sent {
			ut.FromName = b.user.Username
			ut.FromEmail = b.email()
			if last := smsgs[len(smsgs)-1]; len(last.ToAddrs) > 0 {
				ut.To = strings.Join(last.ToAddrs, ", ")
			}
		} else {
			for i := len(smsgs) - 1; i >= 0; i-- {
				if smsgs[i].Direction == "in" {
					ut.FromName = smsgs[i].FromName
					ut.FromEmail = smsgs[i].FromAddr
					break
				}
			}
		}
		for _, m := range smsgs {
			ut.Messages = append(ut.Messages, tui.Message{
				FromName:  m.FromName,
				FromEmail: m.FromAddr,
				To:        strings.Join(m.ToAddrs, ", "),
				Date:      tui.FormatMessageTime(m.CreatedAt),
				Body:      m.BodyText,
			})
		}
		out = append(out, ut)
	}
	return out, nil
}

func (b inboxBackend) SetThreadUnread(id string, unread bool) error {
	threadID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return fmt.Errorf("bad thread id %q: %w", id, err)
	}
	if unread {
		return b.st.MarkThreadUnread(threadID)
	}
	return b.st.MarkThreadRead(threadID)
}

func (b inboxBackend) MintInvite() (tui.InviteInfo, error) {
	if !b.user.IsOwner {
		return tui.InviteInfo{}, tui.ErrOwnerOnly
	}
	now := time.Now()
	for attempt := 0; attempt < 5; attempt++ {
		code, err := mail.MintInviteCode(rand.Reader)
		if err != nil {
			return tui.InviteInfo{}, fmt.Errorf("mint invite code: %w", err)
		}
		inv, err := b.st.CreateInvite(code, b.user.ID, now, mail.InviteTTL)
		if err == nil {
			return tui.InviteInfo{Code: inv.Code, Expires: inv.ExpiresAt}, nil
		}
		if errors.Is(err, store.ErrInviteExists) {
			continue
		}
		return tui.InviteInfo{}, fmt.Errorf("create invite: %w", err)
	}
	return tui.InviteInfo{}, errors.New("could not find a free invite code")
}

func (b inboxBackend) Keys() ([]tui.SSHKeyInfo, error) {
	keys, err := b.st.ListKeys(b.user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]tui.SSHKeyInfo, 0, len(keys))
	for _, k := range keys {
		out = append(out, tui.SSHKeyInfo{
			Label:       k.Comment,
			Type:        keyTypeLabel(k.KeyType),
			Fingerprint: k.Fingerprint,
			Added:       k.CreatedAt,
			Current:     k.Fingerprint == b.sessionFP,
		})
	}
	return out, nil
}

func keyTypeLabel(t string) string {
	t = strings.TrimPrefix(t, "ssh-")
	if strings.HasPrefix(t, "ecdsa-sha2-") {
		return "ecdsa"
	}
	return t
}

func shortFingerprint(fp string) string {
	if len(fp) <= 20 {
		return fp
	}
	return fp[:13] + "…" + fp[len(fp)-4:]
}
