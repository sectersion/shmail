package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/tui"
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

func TestChatBackendRevokeInvite(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	now := time.Now()
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	mayaBackend := inboxBackend{st: st, user: maya, cfg: b.cfg}
	if _, err := mayaBackend.ChatJoin("#general", ""); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	arjun, err := st.CreateUser("arjun", false, now)
	if err != nil {
		t.Fatalf("CreateUser arjun: %v", err)
	}
	arjunBackend := inboxBackend{st: st, user: arjun, cfg: b.cfg}
	if err := b.ChatSetMode("#general", "+i"); err != nil {
		t.Fatalf("set +i: %v", err)
	}
	if err := b.ChatInvite("#general", "nobody"); err == nil || !strings.Contains(err.Error(), "registered") {
		t.Fatalf("invite unknown = %v, want registered error", err)
	}
	if err := b.ChatInvite("#general", "arjun"); err != nil {
		t.Fatalf("invite arjun: %v", err)
	}
	state, err := b.ChatState("#general")
	if err != nil || len(state.Invites) != 1 || state.Invites[0] != "arjun" {
		t.Fatalf("state invites = %+v, %v", state.Invites, err)
	}
	if err := mayaBackend.ChatRevokeInvite("#general", "arjun"); err == nil || !strings.Contains(err.Error(), "permission") {
		t.Fatalf("non-op revoke = %v, want permission error", err)
	}
	if err := b.ChatRevokeInvite("#general", "arjun"); err != nil {
		t.Fatalf("owner revoke: %v", err)
	}
	state, err = b.ChatState("#general")
	if err != nil || len(state.Invites) != 0 {
		t.Fatalf("invites after revoke = %+v, %v", state.Invites, err)
	}
	if _, err := arjunBackend.ChatJoin("#general", ""); err == nil || !strings.Contains(err.Error(), "invite-only") {
		t.Fatalf("revoked join = %v, want invite-only", err)
	}
	if err := b.ChatRevokeInvite("#general", "arjun"); err == nil || !strings.Contains(err.Error(), "no pending invite") {
		t.Fatalf("second revoke = %v, want no pending invite", err)
	}
}

func TestChatBackendPresenceMarkers(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	now := time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)
	reg := presence.NewWithClock(time.Minute, func() time.Time { return now })
	b.presence = reg
	b.sessionID = reg.Add(b.user.Username, "SHA256:owner", "203.0.113.1:2200")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}

	arjun, err := st.CreateUser("arjun", false, now)
	if err != nil {
		t.Fatalf("CreateUser arjun: %v", err)
	}
	arjunBackend := inboxBackend{st: st, user: arjun, cfg: b.cfg, presence: reg}
	arjunBackend.sessionID = reg.Add("arjun", "SHA256:arjun", "203.0.113.2:2200")
	if _, err := arjunBackend.ChatJoin("#general", ""); err != nil {
		t.Fatalf("arjun join: %v", err)
	}
	if err := b.ChatSend("#general", "msg", "hello"); err != nil {
		t.Fatalf("ChatSend: %v", err)
	}

	state, err := b.ChatState("#general")
	if err != nil {
		t.Fatalf("ChatState: %v", err)
	}
	found := map[string]tui.ChatMember{}
	for _, m := range state.Members {
		found[m.Username] = m
	}
	if !found["oliver"].Online || !found["arjun"].Online {
		t.Fatalf("members should be online: %+v", state.Members)
	}
	if got := reg.UserStatus("oliver"); len(got.Channels) != 1 || got.Channels[0] != "#general" {
		t.Fatalf("active channel = %+v", got)
	}

	now = now.Add(2 * time.Minute)
	state, err = b.ChatState("#general")
	if err != nil {
		t.Fatalf("ChatState idle: %v", err)
	}
	for _, m := range state.Members {
		if m.Username == "arjun" && (!m.Online || !m.Idle) {
			t.Fatalf("arjun should be online+idle: %+v", m)
		}
	}
}

func TestChatBackendAway(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	now := time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)
	reg := presence.NewWithClock(time.Minute, func() time.Time { return now })
	b.presence = reg
	b.sessionID = reg.Add(b.user.Username, "SHA256:owner", "203.0.113.1:2200")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}

	if err := b.ChatAway("lunch"); err != nil {
		t.Fatalf("ChatAway: %v", err)
	}
	info, err := b.ChatWhois("oliver")
	if err != nil || info.Away != "lunch" || !info.Online {
		t.Fatalf("ChatWhois after away = %+v, %v", info, err)
	}
	who, err := b.ChatWho("#general")
	if err != nil {
		t.Fatalf("ChatWho: %v", err)
	}
	found := false
	for _, mem := range who {
		if mem.Username == "oliver" {
			found = true
			if mem.Away != "lunch" {
				t.Fatalf("who member away = %+v", mem)
			}
		}
	}
	if !found {
		t.Fatalf("oliver missing from who: %+v", who)
	}
	if err := b.ChatAway(""); err != nil {
		t.Fatalf("clear away: %v", err)
	}
	if info, _ := b.ChatWhois("oliver"); info.Away != "" {
		t.Fatalf("away not cleared: %+v", info)
	}
	if err := b.ChatAway("lunch\x1b[31mPWN\x1b[0m"); err != nil {
		t.Fatalf("ChatAway sanitized: %v", err)
	}
	if info, _ := b.ChatWhois("oliver"); info.Away != "lunchPWN" || strings.ContainsAny(info.Away, "\x1b") {
		t.Fatalf("ChatAway sanitized value = %q", info.Away)
	}
	if err := b.ChatAway(strings.Repeat("x", 121)); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("ChatAway long err = %v", err)
	}

	noPresence := inboxBackend{st: st, user: b.user, cfg: b.cfg}
	if err := noPresence.ChatAway("x"); err == nil || !strings.Contains(err.Error(), "presence") {
		t.Fatalf("no presence error = %v", err)
	}
}

func TestChatBackendSearch(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	if err := b.ChatSend("#general", "msg", "a searchable backend phrase"); err != nil {
		t.Fatalf("ChatSend: %v", err)
	}
	hits, err := b.ChatSearch("searchable")
	if err != nil || len(hits) != 1 || hits[0].Channel != "#general" || !strings.Contains(hits[0].Snippet, "searchable") {
		t.Fatalf("ChatSearch = %+v, %v", hits, err)
	}
	if hits, err := b.ChatSearch("missingterm"); err != nil || len(hits) != 0 {
		t.Fatalf("missing search = %+v, %v", hits, err)
	}
	_ = st
}

func TestChatBackendDirectoryWhoAndWhois(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	arjun, err := st.CreateUser("arjun", false, time.Now())
	if err != nil {
		t.Fatalf("CreateUser arjun: %v", err)
	}
	arjunBackend := inboxBackend{st: st, user: arjun, cfg: b.cfg}
	if _, err := arjunBackend.ChatJoin("#general", ""); err != nil {
		t.Fatalf("arjun join: %v", err)
	}
	dir, err := b.ChatDirectory()
	if err != nil || len(dir) != 1 || dir[0].Name != "#general" || dir[0].MemberCount != 2 {
		t.Fatalf("ChatDirectory = %+v, %v", dir, err)
	}
	who, err := b.ChatWho("#general")
	if err != nil || len(who) != 2 {
		t.Fatalf("ChatWho = %+v, %v", who, err)
	}
	info, err := b.ChatWhois("arjun")
	if err != nil || info.Username != "arjun" || len(info.Channels) != 1 || info.Channels[0] != "#general" {
		t.Fatalf("ChatWhois = %+v, %v", info, err)
	}
	if _, err := b.ChatWhois("nobody"); err == nil || !strings.Contains(err.Error(), "isn't registered") {
		t.Fatalf("unknown whois err = %v", err)
	}
}

func TestChatBackendExport(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	if err := b.ChatSend("#general", "msg", "hello export"); err != nil {
		t.Fatalf("ChatSend: %v", err)
	}
	exp, err := b.ChatExport("#general")
	if err != nil || exp.Channel != "#general" || len(exp.Messages) < 2 {
		t.Fatalf("ChatExport = %+v, %v", exp, err)
	}
	text := tui.FormatChatExport(exp)
	if !strings.Contains(text, "# #general") || !strings.Contains(text, "hello export") {
		t.Fatalf("formatted export:\n%s", text)
	}
	_ = st
}

func TestChatBackendDirectMessages(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	maya, err := st.CreateUser("maya", false, time.Now())
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	mayaBackend := inboxBackend{st: st, user: maya, cfg: b.cfg}
	if err := b.ChatSend("@maya", "msg", "hello dm"); err != nil {
		t.Fatalf("ChatSend DM: %v", err)
	}
	channels, err := b.ChatChannels()
	if err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	found := false
	for _, ch := range channels {
		if ch.Name == "@maya" && ch.Kind == "dm" {
			found = true
		}
	}
	if !found {
		t.Fatalf("DM missing from channels: %+v", channels)
	}
	state, err := mayaBackend.ChatState("@oliver")
	if err != nil || len(state.Messages) != 1 || state.Messages[0].Body != "hello dm" {
		t.Fatalf("maya DM state = %+v, %v", state, err)
	}
	if err := b.ChatSetTopic("@maya", "nope"); err == nil {
		t.Fatal("DM topic should fail")
	}
}

func TestChatBackendEditDelete(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	if err := b.ChatSend("#general", "msg", "original message"); err != nil {
		t.Fatalf("ChatSend: %v", err)
	}
	state, err := b.ChatState("#general")
	if err != nil {
		t.Fatalf("ChatState: %v", err)
	}
	var id int64
	for _, m := range state.Messages {
		if m.Body == "original message" {
			id = m.ID
		}
	}
	if id == 0 {
		t.Fatalf("posted message missing: %+v", state.Messages)
	}
	if err := b.ChatEdit(id, "changed message"); err != nil {
		t.Fatalf("ChatEdit: %v", err)
	}
	state, _ = b.ChatState("#general")
	foundChanged := false
	for _, m := range state.Messages {
		if m.ID == id && m.Body == "changed message" && !m.EditedAt.IsZero() {
			foundChanged = true
		}
	}
	if !foundChanged {
		t.Fatalf("edited message missing: %+v", state.Messages)
	}
	if err := b.ChatDelete(id); err != nil {
		t.Fatalf("ChatDelete: %v", err)
	}
	state, _ = b.ChatState("#general")
	foundDeleted := false
	for _, m := range state.Messages {
		if m.ID == id && m.Body == "[deleted]" && !m.DeletedAt.IsZero() {
			foundDeleted = true
		}
	}
	if !foundDeleted {
		t.Fatalf("deleted message missing: %+v", state.Messages)
	}
	if err := b.ChatEdit(id, "too late"); err == nil || !strings.Contains(err.Error(), "deleted") {
		t.Fatalf("edit deleted err = %v", err)
	}
	_ = st
}

func TestChatBackendOlderPages(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	state, err := b.ChatChannels()
	if err != nil || len(state) == 0 {
		t.Fatalf("ChatChannels = %+v, %v", state, err)
	}
	cs, err := b.ChatState("#general")
	if err != nil {
		t.Fatalf("ChatState: %v", err)
	}
	chID := int64(1)
	now := time.Now().Unix()
	for i := 0; i < 110; i++ {
		if _, err := st.DB().Exec(
			`INSERT INTO chat_messages (channel_id, user_id, kind, body, created_at) VALUES (?, ?, 'msg', ?, ?)`,
			chID, b.user.ID, fmt.Sprintf("page history %d", i), now+int64(i),
		); err != nil {
			t.Fatalf("insert history: %v", err)
		}
	}
	cs, err = b.ChatState("#general")
	if err != nil || !cs.HasMore || len(cs.Messages) != 100 {
		t.Fatalf("state hasMore=%v len=%d err=%v", cs.HasMore, len(cs.Messages), err)
	}
	older, hasMore, err := b.ChatOlder("#general", cs.Messages[0].ID)
	if err != nil || len(older) == 0 || hasMore {
		t.Fatalf("ChatOlder = len %d hasMore %v err %v", len(older), hasMore, err)
	}
}

func TestChatBackendReply(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatChannels(); err != nil {
		t.Fatalf("ChatChannels: %v", err)
	}
	if err := b.ChatSend("#general", "msg", "original"); err != nil {
		t.Fatalf("ChatSend: %v", err)
	}
	state, err := b.ChatState("#general")
	if err != nil || len(state.Messages) == 0 {
		t.Fatalf("ChatState = %+v, %v", state, err)
	}
	target := state.Messages[len(state.Messages)-1]
	if err := b.ChatReply("#general", target.ID, "reply body"); err != nil {
		t.Fatalf("ChatReply: %v", err)
	}
	state, _ = b.ChatState("#general")
	last := state.Messages[len(state.Messages)-1]
	if last.Body != "reply body" || last.ReplyToID != target.ID || last.ReplyToSnippet != "original" {
		t.Fatalf("reply message = %+v", last)
	}
	exp, err := b.ChatExport("#general")
	if err != nil {
		t.Fatalf("ChatExport: %v", err)
	}
	text := tui.FormatChatExport(exp)
	if !strings.Contains(text, "↳ reply to "+b.user.Username+": original") {
		t.Fatalf("export missing reply quote:\n%s", text)
	}
	_ = st
}

func TestChatBackendKick(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if _, err := b.ChatJoin("#general", ""); err != nil {
		t.Fatalf("owner join: %v", err)
	}
	now := time.Now()
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	mayaBackend := inboxBackend{st: st, user: maya, cfg: b.cfg}
	if _, err := mayaBackend.ChatJoin("#general", ""); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if err := mayaBackend.ChatKick("#general", "oliver", "nope"); err == nil || !strings.Contains(err.Error(), "permission") {
		t.Fatalf("member kick error = %v", err)
	}
	if err := b.ChatKick("#general", "maya", "bye"); err != nil {
		t.Fatalf("owner kick: %v", err)
	}
	members, err := st.ChatChannelMembers("#general")
	if err != nil {
		t.Fatalf("ChatChannelMembers: %v", err)
	}
	for _, m := range members {
		if m.Username == "maya" {
			t.Fatalf("kicked member still present: %+v", members)
		}
	}
}
