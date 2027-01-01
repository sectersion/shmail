package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/presence"
	sshserver "github.com/sectersion/shmail/internal/ssh"
	"github.com/sectersion/shmail/internal/tui"
)

func TestBackendOwnerAudit(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	sshserver.ResetAuthIncidents()
	now := time.Now()
	reg := presence.NewWithClock(time.Minute, func() time.Time { return now })
	b.presence = reg
	b.sessionID = reg.Add("oliver", "SHA256:owner", "203.0.113.1:2200")
	other := reg.Add("maya", "SHA256:maya", "203.0.113.2:2200")
	reg.SetAway(other, "lunch")
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	if err := st.AddAccountEvent(maya.ID, "login", "signed in with ed25519", "maya", now); err != nil {
		t.Fatalf("AddAccountEvent: %v", err)
	}
	sshserver.RecordAuthIncident("198.51.100.7", "oliver", "SHA256:bad", "unknown key", true)

	info, err := b.OwnerAudit()
	if err != nil {
		t.Fatalf("OwnerAudit: %v", err)
	}
	if info.GlobalLimit != b.cfg.DailySendBudget || info.GlobalSends != 0 {
		t.Fatalf("budget = %d/%d, want 0/%d", info.GlobalSends, info.GlobalLimit, b.cfg.DailySendBudget)
	}
	if len(info.ActiveSessions) != 2 {
		t.Fatalf("sessions = %+v", info.ActiveSessions)
	}
	cur := 0
	for _, s := range info.ActiveSessions {
		if s.Current {
			cur++
			if s.Username != "oliver" {
				t.Fatalf("current session = %+v", s)
			}
		}
		if s.Username == "maya" && s.Away != "lunch" {
			t.Fatalf("maya session = %+v", s)
		}
	}
	if cur != 1 {
		t.Fatalf("current sessions = %d, sessions=%+v", cur, info.ActiveSessions)
	}
	if len(info.AuthIncidents) != 1 || info.AuthIncidents[0].Remote != "198.51.100.7" || !info.AuthIncidents[0].Blocked {
		t.Fatalf("auth incidents = %+v", info.AuthIncidents)
	}
	if len(info.RecentEvents) == 0 || info.RecentEvents[0].Username != "maya" || info.RecentEvents[0].Kind != "login" {
		t.Fatalf("recent events = %+v", info.RecentEvents)
	}

	nonOwner := b
	nonOwner.user = maya
	if _, err := nonOwner.OwnerAudit(); !errors.Is(err, tui.ErrOwnerOnly) {
		t.Fatalf("non-owner OwnerAudit = %v, want ErrOwnerOnly", err)
	}
	sshserver.ResetAuthIncidents()
}

func TestAuditCommandOutput(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	sshserver.ResetAuthIncidents()
	now := time.Now()
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	if err := st.AddAccountEvent(maya.ID, "login", "signed in with ed25519", "maya", now); err != nil {
		t.Fatalf("AddAccountEvent: %v", err)
	}
	reg := presence.NewWithClock(time.Minute, func() time.Time { return now })
	b.presence = reg
	b.sessionID = reg.Add("oliver", "SHA256:owner", "203.0.113.1:2200")
	reg.Add("maya", "SHA256:maya", "203.0.113.2:2200")
	sshserver.RecordAuthIncident("198.51.100.7", "oliver", "SHA256:bad", "unknown key", true)

	var buf bytes.Buffer
	if err := runAuditCommand(&buf, b, nil); err != nil {
		t.Fatalf("runAuditCommand: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"global sends today: 0/60", "active sessions: 2", "oliver 203.0.113.1:2200 active",
		"maya 203.0.113.2:2200 active", "suspicious auth: 1", "198.51.100.7 unknown key user oliver blocked",
		"recent account events:", "maya login signed in with ed25519",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("audit output missing %q:\n%s", want, out)
		}
	}

	buf.Reset()
	if err := runAuditCommand(&buf, b, []string{"--json"}); err != nil {
		t.Fatalf("runAuditCommand --json: %v", err)
	}
	var parsed struct {
		GlobalSends    int `json:"global_sends_today"`
		GlobalLimit    int `json:"global_limit"`
		ActiveSessions []struct {
			Username string `json:"username"`
			Current  bool   `json:"current"`
		} `json:"active_sessions"`
		AuthIncidents []struct {
			Remote  string `json:"remote"`
			Blocked bool   `json:"blocked"`
		} `json:"auth_incidents"`
		RecentEvents []struct {
			Username string `json:"username"`
			Kind     string `json:"kind"`
		} `json:"recent_events"`
	}
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("audit json: %v\n%s", err, buf.String())
	}
	if parsed.GlobalLimit != b.cfg.DailySendBudget || len(parsed.ActiveSessions) != 2 || len(parsed.AuthIncidents) != 1 || !parsed.AuthIncidents[0].Blocked {
		t.Fatalf("parsed audit = %+v", parsed)
	}
	if len(parsed.RecentEvents) == 0 || parsed.RecentEvents[0].Username != "maya" || parsed.RecentEvents[0].Kind != "login" {
		t.Fatalf("parsed events = %+v", parsed.RecentEvents)
	}

	nonOwner := b
	nonOwner.user = maya
	buf.Reset()
	if err := runAuditCommand(&buf, nonOwner, nil); err == nil || !strings.Contains(err.Error(), "owner only") {
		t.Fatalf("non-owner audit = %v, want owner only", err)
	}
	sshserver.ResetAuthIncidents()
}
