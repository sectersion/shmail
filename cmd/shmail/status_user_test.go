package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSSHPortFromAddr(t *testing.T) {
	cases := map[string]string{
		":2222":          "2222",
		"0.0.0.0:2200":   "2200",
		"[::]:2022":      "2022",
		"localhost:2222": "2222",
		"":               "2222",
		"nope":           "2222",
		"0.0.0.0:0":      "2222",
	}
	for addr, want := range cases {
		if got := sshPortFromAddr(addr); got != want {
			t.Errorf("sshPortFromAddr(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestSSHStatusAndHelpEndpoints(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	ownerSigner, ownerFP := newClientKey(t)
	if _, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(ownerFP), now); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	publicSigner, _ := newClientKey(t)

	out, errOut, code := runSSHCommand(t, addr, "status", publicSigner, "status --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("public status --json exit=%d stderr=%q", code, errOut)
	}
	var public struct {
		Service          string          `json:"service"`
		Domain           string          `json:"domain"`
		SSHPort          string          `json:"ssh_port"`
		KeyEnrolled      bool            `json:"key_enrolled"`
		Account          string          `json:"account"`
		GlobalDailyLimit int             `json:"global_daily_limit"`
		Mailbox          json.RawMessage `json:"mailbox"`
	}
	if err := json.Unmarshal([]byte(out), &public); err != nil {
		t.Fatalf("public status json = %v\n%s", err, out)
	}
	if public.Service != "ok" || public.Domain != cfg.Domain || public.SSHPort != "2222" || public.KeyEnrolled || public.Account != "" || public.GlobalDailyLimit != 60 || len(public.Mailbox) != 0 {
		t.Fatalf("public status = %+v\n%s", public, out)
	}

	out, errOut, code = runSSHCommand(t, addr, "status", publicSigner, "", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "shmail status") || !strings.Contains(out, "key: not enrolled") || !strings.Contains(out, "global sends today: 0/60") {
		t.Fatalf("public status text exit=%d stderr=%q out=%q", code, errOut, out)
	}

	out, errOut, code = runSSHCommand(t, addr, "status", ownerSigner, "status --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("owner status --json exit=%d stderr=%q", code, errOut)
	}
	var owner struct {
		KeyEnrolled bool   `json:"key_enrolled"`
		Account     string `json:"account"`
		Email       string `json:"email"`
		Owner       bool   `json:"owner"`
		DailyLimit  int    `json:"daily_limit"`
		MinuteLimit int    `json:"minute_limit"`
		Mailbox     struct {
			Threads int `json:"threads"`
			Unread  int `json:"unread"`
			Spam    int `json:"spam"`
		} `json:"mailbox"`
	}
	if err := json.Unmarshal([]byte(out), &owner); err != nil {
		t.Fatalf("owner status json = %v\n%s", err, out)
	}
	if !owner.KeyEnrolled || owner.Account != "oliver" || owner.Email != "oliver@"+cfg.Domain || !owner.Owner || owner.DailyLimit != 10 || owner.MinuteLimit != 3 {
		t.Fatalf("owner status = %+v\n%s", owner, out)
	}
	if owner.Mailbox.Threads != 0 || owner.Mailbox.Unread != 0 || owner.Mailbox.Spam != 0 {
		t.Fatalf("owner mailbox = %+v", owner.Mailbox)
	}

	out, errOut, code = runSSHCommand(t, addr, "status", ownerSigner, "status", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "key: enrolled (oliver)") || !strings.Contains(out, "mailbox: 0 threads") || !strings.Contains(out, "sends today: 0/10") {
		t.Fatalf("owner status text exit=%d stderr=%q out=%q", code, errOut, out)
	}

	out, errOut, code = runSSHCommand(t, addr, "status", publicSigner, "status --help", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "read-only service status") || !strings.Contains(out, "ssh status@"+cfg.Domain+" -p 2222") {
		t.Fatalf("status help exit=%d stderr=%q out=%q", code, errOut, out)
	}
	_, errOut, code = runSSHCommand(t, addr, "status", publicSigner, "delete-everything", "")
	if code != 1 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("status unknown exit=%d stderr=%q", code, errOut)
	}

	out, errOut, code = runSSHCommand(t, addr, "help", publicSigner, "", "")
	if code != 0 || errOut != "" {
		t.Fatalf("help@ exit=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"email over SSH",
		"ssh register@" + cfg.Domain + " -p 2222",
		"ssh who@" + cfg.Domain + " -p 2222",
		"who --json",
		"ssh status@" + cfg.Domain + " -p 2222",
		"ssh finger@" + cfg.Domain + " -p 2222",
		"finger --json",
		"ssh whois@" + cfg.Domain + " -p 2222",
		"whois #channel",
		"ssh <user>@" + cfg.Domain + " -p 2222 \"help\"",
		"public keys only",
		"finger@, and whois@ accept",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help@ output missing %q:\n%s", want, out)
		}
	}
	out2, errOut, code := runSSHCommand(t, addr, "help", publicSigner, "help", "")
	if code != 0 || errOut != "" || out2 != out {
		t.Fatalf("help@ with command exit=%d stderr=%q same=%v", code, errOut, out2 == out)
	}
}
