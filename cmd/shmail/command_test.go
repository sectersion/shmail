package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/store"
)

func runSSHCommand(t *testing.T, addr, user string, signer gossh.Signer, command, stdin string) (stdout, stderr string, exitCode int) {
	t.Helper()
	client, err := gossh.Dial("tcp", addr, clientConfig(user, signer))
	if err != nil {
		t.Fatalf("dial %s: %v", user, err)
	}
	t.Cleanup(func() { _ = client.Close() })
	sess, err := client.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	var out, errOut strings.Builder
	sess.Stdout = &out
	sess.Stderr = &errOut
	if stdin != "" {
		sess.Stdin = strings.NewReader(stdin)
	}
	err = sess.Run(command)
	if err != nil {
		var exitErr *gossh.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %q: %v", command, err)
		}
		exitCode = exitErr.ExitStatus()
	}
	return out.String(), errOut.String(), exitCode
}

func TestSSHCommandSearchReadExport(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if ok, err := st.SeedDemoMail(owner.ID, owner.Username+"@"+cfg.Domain, now); err != nil || !ok {
		t.Fatalf("SeedDemoMail = %v, %v", ok, err)
	}
	threads, err := st.ListThreads(owner.ID)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	var maya store.Thread
	for _, th := range threads {
		if strings.Contains(th.Subject, "ssh email demo") {
			maya = th
			break
		}
	}
	if maya.ID == 0 {
		t.Fatalf("demo thread not found: %+v", threads)
	}

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "search maya", "")
	if code != 0 || errOut != "" {
		t.Fatalf("search exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, fmt.Sprintf("%d\t", maya.ID)) || !strings.Contains(out, "maya@chen.dev") || !strings.Contains(out, "Re: ssh email demo") {
		t.Fatalf("search output:\n%s", out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, fmt.Sprintf("read %d", maya.ID), "")
	if code != 0 || errOut != "" {
		t.Fatalf("read exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "From: Maya Chen <maya@chen.dev>") || !strings.Contains(out, "can I try it?") {
		t.Fatalf("read output:\n%s", out)
	}

	// Mbox escaping: a body line starting with "From " must be escaped.
	if _, err := st.InsertMessage(store.Message{
		ThreadID: maya.ID, UserID: owner.ID, Direction: "in",
		FromName: "Maya", FromAddr: "maya@chen.dev", ToAddrs: []string{owner.Username + "@" + cfg.Domain},
		Subject: "mbox escape", BodyText: "From the start\nhello from mbox", CreatedAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "export maya", "")
	if code != 0 || errOut != "" {
		t.Fatalf("export exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "From maya@chen.dev ") || !strings.Contains(out, "Subject: Re: ssh email demo") || !strings.Contains(out, ">From the start") {
		t.Fatalf("export output:\n%s", out)
	}
}

func TestSSHCommandHelpErrorsAndRestrictions(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	signer, fp := newClientKey(t)
	if _, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), time.Now()); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "help", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "shmail command mode") || !strings.Contains(out, "export") {
		t.Fatalf("help exit=%d out=%q err=%q", code, out, errOut)
	}
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "nope", ""); code != 1 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown command exit=%d err=%q", code, errOut)
	}
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "send --to maya@chen.dev --subject hi", "hello"); code != 1 || !strings.Contains(errOut, "Resend isn't configured") {
		t.Fatalf("send without key exit=%d err=%q", code, errOut)
	}
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "read 999", ""); code != 1 || !strings.Contains(errOut, "thread not found") {
		t.Fatalf("read missing exit=%d err=%q", code, errOut)
	}

	registerSigner, _ := newClientKey(t)
	if _, errOut, code = runSSHCommand(t, addr, "register", registerSigner, "search", ""); code != 1 || !strings.Contains(errOut, "registered accounts") {
		t.Fatalf("register command exit=%d err=%q", code, errOut)
	}
}
