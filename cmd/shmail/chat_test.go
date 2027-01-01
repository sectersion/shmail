package main

import (
	"strings"
	"testing"
	"time"
)

func TestChatBackendModesAndPermissions(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	channels, err := b.ChatChannels()
	if err != nil || len(channels) != 1 || channels[0].Name != "#general" {
		t.Fatalf("ChatChannels = %+v, %v", channels, err)
	}
	if err := b.ChatSend("#general", "msg", "hello chat"); err != nil {
		t.Fatalf("ChatSend: %v", err)
	}
	state, err := b.ChatState("#general")
	if err != nil || len(state.Messages) != 2 || state.Messages[1].Body != "hello chat" {
		t.Fatalf("ChatState = %+v, %v", state, err)
	}

	now := time.Now()
	arjun, err := st.CreateUser("arjun", false, now)
	if err != nil {
		t.Fatalf("CreateUser arjun: %v", err)
	}
	arjunBackend := inboxBackend{st: st, user: arjun, cfg: b.cfg}
	if _, err := arjunBackend.ChatJoin("#general", ""); err != nil {
		t.Fatalf("arjun join: %v", err)
	}
	if err := b.ChatSetMode("#general", "+m"); err != nil {
		t.Fatalf("set +m: %v", err)
	}
	if err := arjunBackend.ChatSend("#general", "msg", "blocked"); err == nil || !strings.Contains(err.Error(), "moderated") {
		t.Fatalf("unvoiced send error = %v", err)
	}
	if err := b.ChatSetMode("#general", "+v arjun"); err != nil {
		t.Fatalf("voice arjun: %v", err)
	}
	if err := arjunBackend.ChatSend("#general", "msg", "now voiced"); err != nil {
		t.Fatalf("voiced send: %v", err)
	}
	if err := arjunBackend.ChatSetMode("#general", "+m"); err == nil || !strings.Contains(err.Error(), "permission") {
		t.Fatalf("unvoiced mode error = %v", err)
	}
	if err := b.ChatSetMode("#general", "+o arjun"); err != nil {
		t.Fatalf("op arjun: %v", err)
	}
	if err := arjunBackend.ChatSetTopic("#general", "new topic"); err != nil {
		t.Fatalf("op topic: %v", err)
	}
	if err := b.ChatSetMode("#general", "+k secret"); err != nil {
		t.Fatalf("set key: %v", err)
	}
	if _, err := arjunBackend.ChatJoin("#other", ""); err != nil {
		t.Fatalf("create #other: %v", err)
	}
	if err := b.ChatSetMode("#general", "+i"); err != nil {
		t.Fatalf("set +i: %v", err)
	}
	if err := arjunBackend.ChatPart("#general"); err != nil {
		t.Fatalf("arjun part: %v", err)
	}
	if _, err := arjunBackend.ChatJoin("#general", "wrong"); err == nil || !strings.Contains(err.Error(), "key") {
		t.Fatalf("bad key error = %v", err)
	}
}
