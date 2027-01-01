package main

import (
	"encoding/json"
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

func TestCommandUsageTextUsesConfiguredDomainAndPort(t *testing.T) {
	got := commandUsageText("mail.example.com", "2200")
	for _, want := range []string{
		"ssh <user>@mail.example.com -p 2200 \"search [--json] [query]\"",
		"ssh status@mail.example.com -p 2200",
		"ssh who@mail.example.com -p 2200",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "vaultless.dev") || strings.Contains(got, "-p 2222") {
		t.Fatalf("usage still contains deployment defaults:\n%s", got)
	}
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

func TestSSHCommandV2StatusJSONContactsRulesRawAndRetry(t *testing.T) {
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
	if err := st.AllowSender(owner.ID, "maya@chen.dev", now); err != nil {
		t.Fatalf("AllowSender: %v", err)
	}
	if err := st.BlockSender(owner.ID, "spam@example.com", now); err != nil {
		t.Fatalf("BlockSender: %v", err)
	}
	threads, err := st.SearchThreads(owner.ID, "maya")
	if err != nil || len(threads) == 0 {
		t.Fatalf("SearchThreads: %+v, %v", threads, err)
	}
	maya := threads[0]

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "status", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "account: "+cfg.Owner) || !strings.Contains(out, "sends today: ") || !strings.Contains(out, "/10") || !strings.Contains(out, "online: true") {
		t.Fatalf("status exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "status --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("status json exit=%d stderr=%q", code, errOut)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("status json decode: %v\n%s", err, out)
	}
	if status["account"] != cfg.Owner || status["daily_limit"].(float64) != 10 || status["online"] != true {
		t.Fatalf("status json = %+v", status)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "search --json maya", "")
	if code != 0 || errOut != "" {
		t.Fatalf("search json exit=%d stderr=%q", code, errOut)
	}
	var search []map[string]any
	if err := json.Unmarshal([]byte(out), &search); err != nil || len(search) == 0 {
		t.Fatalf("search json = %+v, %v\n%s", search, err, out)
	}
	if search[0]["subject"] == "" || search[0]["id"].(float64) != float64(maya.ID) {
		t.Fatalf("search json row = %+v", search[0])
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, fmt.Sprintf("read --json %d", maya.ID), "")
	if code != 0 || errOut != "" {
		t.Fatalf("read json exit=%d stderr=%q", code, errOut)
	}
	var read map[string]any
	if err := json.Unmarshal([]byte(out), &read); err != nil || read["thread_id"].(float64) != float64(maya.ID) {
		t.Fatalf("read json = %+v, %v\n%s", read, err, out)
	}
	if msgs, ok := read["messages"].([]any); !ok || len(msgs) == 0 {
		t.Fatalf("read json messages = %+v", read["messages"])
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "export --json maya", "")
	if code != 0 || errOut != "" {
		t.Fatalf("export json exit=%d stderr=%q", code, errOut)
	}
	var exported []map[string]any
	if err := json.Unmarshal([]byte(out), &exported); err != nil || len(exported) == 0 || exported[0]["body"] == "" {
		t.Fatalf("export json = %+v, %v\n%s", exported, err, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, fmt.Sprintf("raw %d", maya.ID), "")
	if code != 0 || errOut != "" || !strings.Contains(out, "Status: received") || !strings.Contains(out, "can I try it?") {
		t.Fatalf("raw exit=%d stderr=%q out=%q", code, errOut, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "contacts", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "maya@chen.dev") {
		t.Fatalf("contacts exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "contacts --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("contacts json exit=%d stderr=%q", code, errOut)
	}
	var contacts []map[string]any
	if err := json.Unmarshal([]byte(out), &contacts); err != nil || len(contacts) == 0 {
		t.Fatalf("contacts json = %+v, %v\n%s", contacts, err, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "rules", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "allow\tmaya@chen.dev") || !strings.Contains(out, "block\tspam@example.com") {
		t.Fatalf("rules exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "rules --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("rules json exit=%d stderr=%q", code, errOut)
	}
	var rules map[string][]string
	if err := json.Unmarshal([]byte(out), &rules); err != nil || len(rules["allow"]) != 1 || len(rules["block"]) != 1 {
		t.Fatalf("rules json = %+v, %v\n%s", rules, err, out)
	}

	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "retry nope", ""); code != 1 || !strings.Contains(errOut, "can't be retried") {
		t.Fatalf("retry bad id exit=%d err=%q", code, errOut)
	}
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "retry", ""); code != 1 || !strings.Contains(errOut, "usage: retry") {
		t.Fatalf("retry usage exit=%d err=%q", code, errOut)
	}
}

func TestSSHCommandChatExport(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if _, err := st.JoinChatChannel(owner.ID, "#general", "", now); err != nil {
		t.Fatalf("JoinChatChannel: %v", err)
	}
	if _, err := st.PostChatMessage(owner.ID, "#general", "msg", "hello export", now.Add(time.Second)); err != nil {
		t.Fatalf("PostChatMessage: %v", err)
	}

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "chat export #general", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "# #general") || !strings.Contains(out, "<"+cfg.Owner+"> hello export") {
		t.Fatalf("chat export exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat export #general --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("chat export json exit=%d stderr=%q", code, errOut)
	}
	var exp map[string]any
	if err := json.Unmarshal([]byte(out), &exp); err != nil || exp["channel"] != "#general" {
		t.Fatalf("chat export json = %+v, %v\n%s", exp, err, out)
	}
	if msgs, ok := exp["messages"].([]any); !ok || len(msgs) < 2 {
		t.Fatalf("chat export json messages = %+v", exp["messages"])
	}
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat export #missing", ""); code != 1 || !strings.Contains(errOut, "channel not found") {
		t.Fatalf("missing channel export exit=%d err=%q", code, errOut)
	}
}

func TestSSHCommandChatListSendLogWho(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if _, err := st.JoinChatChannel(owner.ID, "#general", "", now); err != nil {
		t.Fatalf("JoinChatChannel: %v", err)
	}

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "chat list", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "#general") {
		t.Fatalf("chat list exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat list --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("chat list json exit=%d stderr=%q", code, errOut)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) == 0 || list[0]["name"] != "#general" {
		t.Fatalf("chat list json = %+v, %v\n%s", list, err, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat send #general hello from command", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "sent to #general") {
		t.Fatalf("chat send exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat send #general json send --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("chat send json exit=%d stderr=%q", code, errOut)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(out), &sent); err != nil || sent["sent"] != true {
		t.Fatalf("chat send json = %+v, %v\n%s", sent, err, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat log #general", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "hello from command") {
		t.Fatalf("chat log exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat log #general --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("chat log json exit=%d stderr=%q", code, errOut)
	}
	var logJSON map[string]any
	if err := json.Unmarshal([]byte(out), &logJSON); err != nil || logJSON["channel"] != "#general" {
		t.Fatalf("chat log json = %+v, %v\n%s", logJSON, err, out)
	}

	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat who #general", "")
	if code != 0 || errOut != "" || !strings.Contains(out, cfg.Owner) || !strings.Contains(out, "~") {
		t.Fatalf("chat who exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat who #general --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("chat who json exit=%d stderr=%q", code, errOut)
	}
	var who []map[string]any
	if err := json.Unmarshal([]byte(out), &who); err != nil || len(who) != 1 || who[0]["username"] != cfg.Owner {
		t.Fatalf("chat who json = %+v, %v\n%s", who, err, out)
	}

	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat send #general", ""); code != 1 || !strings.Contains(errOut, "usage: chat send") {
		t.Fatalf("chat send usage exit=%d err=%q", code, errOut)
	}
	if _, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "chat nope", ""); code != 1 || !strings.Contains(errOut, "unknown chat subcommand") {
		t.Fatalf("chat unknown exit=%d err=%q", code, errOut)
	}
}
