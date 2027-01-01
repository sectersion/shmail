package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/presence"
)

func TestWhoCommandOutput(t *testing.T) {
	now := time.Date(2027, 1, 1, 6, 50, 0, 0, time.UTC)
	reg := presence.NewWithClock(time.Minute, func() time.Time { return now })
	oliver := reg.Add("oliver", "SHA256:one", "203.0.113.1:2200")
	reg.Add("oliver", "SHA256:two", "203.0.113.2:2200")
	maya := reg.Add("maya", "SHA256:three", "203.0.113.3:2200")
	reg.SetChatChannel(oliver, "#general")
	reg.SetAway(maya, "lunch")
	now = now.Add(3 * time.Minute)
	reg.Touch(oliver)

	var out bytes.Buffer
	if err := runWhoCommand(&out, reg); err != nil {
		t.Fatalf("runWhoCommand: %v", err)
	}
	got := out.String()
	for _, want := range []string{"USER", "oliver", "online", "#general", "2027-01-01 06:50 UTC", "maya", "idle", "3m", "lunch"} {
		if !strings.Contains(got, want) {
			t.Fatalf("who output missing %q:\n%s", want, got)
		}
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 3 {
		t.Fatalf("who output lines = %d:\n%s", len(lines), got)
	}
}

func TestWhoCommandEmpty(t *testing.T) {
	var out bytes.Buffer
	if err := runWhoCommand(&out, nil); err != nil {
		t.Fatalf("runWhoCommand nil: %v", err)
	}
	if !strings.Contains(out.String(), "no one is online") {
		t.Fatalf("empty output = %q", out.String())
	}
}

func TestSSHWhoEndpointAndRegisteredWho(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	signer, fp := newClientKey(t)
	if _, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), now); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}

	// A live TUI session marks the owner online.
	dialSession(t, addr, cfg.Owner, signer)
	deadline := time.Now().Add(2 * time.Second)
	for {
		users := activePresence.Users()
		if len(users) == 1 && users[0].Username == cfg.Owner {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("owner never appeared in presence: %+v", users)
		}
		time.Sleep(10 * time.Millisecond)
	}

	whoSigner, _ := newClientKey(t)
	out, errOut, code := runSSHCommand(t, addr, "who", whoSigner, "who", "")
	if code != 0 || errOut != "" {
		t.Fatalf("who@ exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, cfg.Owner) || !strings.Contains(out, "online") {
		t.Fatalf("who@ output:\n%s", out)
	}

	// `ssh who@host` with no command (shell request) also serves the directory.
	out, errOut, code = runSSHCommand(t, addr, "who", whoSigner, "", "")
	if code != 0 || errOut != "" || !strings.Contains(out, cfg.Owner) {
		t.Fatalf("who@ shell exit=%d stderr=%q out=%q", code, errOut, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "who", "")
	if code != 0 || errOut != "" || !strings.Contains(out, cfg.Owner) {
		t.Fatalf("registered who exit=%d stderr=%q out=%q", code, errOut, out)
	}
}
