package main

import (
	"io"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/presence"
)

func TestBackendSessionsAndRevoke(t *testing.T) {
	_, _, b := newOutboundBackend(t, nil, "")
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	reg := presence.NewWithClock(time.Minute, func() time.Time { return now })
	b.presence = reg
	b.sessionID = reg.Add("oliver", "SHA256:owner", "203.0.113.1:2200")
	other := reg.Add("oliver", "SHA256:phone", "203.0.113.2:2200")
	maya := reg.Add("maya", "SHA256:maya", "203.0.113.3:2200")
	reg.SetAway(other, "lunch")
	reg.SetChatChannel(other, "#general")
	now = now.Add(3 * time.Minute)

	sessions, err := b.Sessions()
	if err != nil || len(sessions) != 2 {
		t.Fatalf("Sessions = %+v, %v", sessions, err)
	}
	cur, phone := 0, 0
	for _, s := range sessions {
		if s.Current {
			cur++
			if s.ID != b.sessionID {
				t.Fatalf("current session id = %q, want %q", s.ID, b.sessionID)
			}
		}
		if s.ID == other {
			phone++
			if !s.Idle || s.Away != "lunch" || s.Channel != "#general" || s.Fingerprint != "SHA256:phone" {
				t.Fatalf("other session = %+v", s)
			}
		}
	}
	if cur != 1 || phone != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	if err := b.RevokeSession(b.sessionID); err == nil || !strings.Contains(err.Error(), "current session") {
		t.Fatalf("revoke current error = %v", err)
	}
	if err := b.RevokeSession(maya); err == nil || !strings.Contains(err.Error(), "another account") {
		t.Fatalf("revoke cross-account error = %v", err)
	}
	if reg.UserStatus("maya").Sessions != 1 {
		t.Fatal("maya session should survive")
	}
	if err := b.RevokeSession(other); err != nil {
		t.Fatalf("RevokeSession other: %v", err)
	}
	if got := reg.UserStatus("oliver"); got.Sessions != 1 {
		t.Fatalf("oliver sessions after revoke = %d", got.Sessions)
	}
	if err := b.RevokeSession(other); err == nil || !strings.Contains(err.Error(), "already ended") {
		t.Fatalf("second revoke error = %v", err)
	}
	if err := b.RevokeSession(""); err == nil || !strings.Contains(err.Error(), "already ended") {
		t.Fatalf("empty revoke error = %v", err)
	}
	noPresence := inboxBackend{st: b.st, user: b.user, cfg: b.cfg}
	if _, err := noPresence.Sessions(); err != nil {
		t.Fatalf("no presence Sessions: %v", err)
	}
	if err := noPresence.RevokeSession("x"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("no presence revoke error = %v", err)
	}
}

func TestRevokeClosesLiveCommandSession(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	signer, fp := newClientKey(t)
	if _, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), time.Now()); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	client, err := gossh.Dial("tcp", addr, clientConfig(cfg.Owner, signer))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	sess, err := client.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	inR, inW := io.Pipe()
	t.Cleanup(func() { _ = inW.Close(); _ = inR.Close() })
	sess.Stdin = inR
	done := make(chan error, 1)
	go func() { done <- sess.Run("import") }()
	var id string
	deadline := time.Now().Add(3 * time.Second)
	for id == "" {
		for _, info := range activePresence.List() {
			if info.Username == cfg.Owner && info.Fingerprint == fp {
				id = info.ID
			}
		}
		if id == "" {
			if time.Now().After(deadline) {
				t.Fatalf("command session never registered: %+v", activePresence.List())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !activePresence.Revoke(id) {
		t.Fatal("Revoke returned false")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("command session did not close after revoke")
	}
	if got := activePresence.UserStatus(cfg.Owner).Sessions; got != 0 {
		t.Fatalf("sessions after revoke = %d, want 0", got)
	}
}

func TestRevokeClosesLiveSSHSession(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	signer, fp := newClientKey(t)
	if _, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), time.Now()); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	dialSession(t, addr, cfg.Owner, signer)
	dialSession(t, addr, cfg.Owner, signer)
	deadline := time.Now().Add(3 * time.Second)
	for activePresence.UserStatus(cfg.Owner).Sessions < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("sessions never reached 2: %+v", activePresence.List())
		}
		time.Sleep(10 * time.Millisecond)
	}
	infos := activePresence.List()
	if len(infos) < 2 {
		t.Fatalf("presence = %+v", infos)
	}
	if !activePresence.Revoke(infos[0].ID) {
		t.Fatal("Revoke returned false")
	}
	deadline = time.Now().Add(3 * time.Second)
	for activePresence.UserStatus(cfg.Owner).Sessions != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("sessions after revoke = %d, want 1", activePresence.UserStatus(cfg.Owner).Sessions)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
