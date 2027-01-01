package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestChatChannelNameValidation(t *testing.T) {
	valid := map[string]string{
		"#general": "#general",
		"General":  "#general",
		" #dev-1 ": "#dev-1",
	}
	for in, want := range valid {
		got, err := NormalizeChatChannelName(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeChatChannelName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "#", "#a", "#-bad", "#has space", "#way-too-long-name-that-is-over-thirty-one-characters"} {
		if _, err := NormalizeChatChannelName(in); err == nil {
			t.Fatalf("NormalizeChatChannelName(%q) succeeded", in)
		}
	}
}

func TestChatJoinPostModesAndRanks(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	arjun := insertUser(t, s.DB(), "arjun", false)

	state, err := s.JoinChatChannel(oliver, "General", "", now)
	if err != nil {
		t.Fatalf("JoinChatChannel: %v", err)
	}
	if state.Channel.Name != "#general" || len(state.Members) != 1 || state.Members[0].Rank != ChatRankFounder {
		t.Fatalf("created channel state = %+v", state)
	}
	if state.Channel.ModeString() != "" {
		t.Fatalf("new channel modes = %q", state.Channel.ModeString())
	}

	if _, err := s.JoinChatChannel(maya, "#general", "", now.Add(time.Second)); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if _, err := s.PostChatMessage(maya, "#general", "msg", "hello everyone", now.Add(2*time.Second)); err != nil {
		t.Fatalf("maya post: %v", err)
	}
	state, err = s.ChatChannelState(oliver, "#general")
	if err != nil || len(state.Messages) != 3 {
		t.Fatalf("state messages = %+v, %v", state.Messages, err)
	}
	if state.Messages[2].Username != "maya" || state.Messages[2].Body != "hello everyone" {
		t.Fatalf("posted message = %+v", state.Messages[2])
	}

	// +m blocks ordinary members until they are voiced.
	if err := s.SetChatFlag(oliver, "#general", "m", true, now.Add(3*time.Second)); err != nil {
		t.Fatalf("set +m: %v", err)
	}
	if _, err := s.PostChatMessage(maya, "#general", "msg", "blocked", now.Add(4*time.Second)); !errors.Is(err, ErrChatModerated) {
		t.Fatalf("unvoiced post under +m = %v, want ErrChatModerated", err)
	}
	if err := s.SetChatRank(oliver, "#general", "maya", ChatRankVoice, now.Add(5*time.Second)); err != nil {
		t.Fatalf("voice maya: %v", err)
	}
	if _, err := s.PostChatMessage(maya, "#general", "msg", "voiced", now.Add(6*time.Second)); err != nil {
		t.Fatalf("voiced post under +m: %v", err)
	}

	// Ordinary members cannot change modes or topic while +t is on.
	if err := s.SetChatFlag(oliver, "#general", "t", true, now.Add(7*time.Second)); err != nil {
		t.Fatalf("set +t: %v", err)
	}
	if err := s.SetChatTopic(maya, "#general", "hijack", now.Add(8*time.Second)); !errors.Is(err, ErrChatPrivileges) {
		t.Fatalf("voiced topic under +t = %v, want ErrChatPrivileges", err)
	}
	if err := s.SetChatTopic(oliver, "#general", "shmail lounge", now.Add(9*time.Second)); err != nil {
		t.Fatalf("op topic: %v", err)
	}

	// Invite-only blocks arjun until invited.
	if err := s.SetChatFlag(oliver, "#general", "i", true, now.Add(10*time.Second)); err != nil {
		t.Fatalf("set +i: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#general", "", now.Add(11*time.Second)); !errors.Is(err, ErrChatInviteOnly) {
		t.Fatalf("uninvited join = %v, want ErrChatInviteOnly", err)
	}
	if err := s.InviteChatUser(maya, "#general", "arjun", now.Add(12*time.Second)); err != nil {
		t.Fatalf("invite arjun: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#general", "", now.Add(13*time.Second)); err != nil {
		t.Fatalf("invited join: %v", err)
	}

	// Halfops can kick ordinary members but not ops; bans block rejoining.
	if err := s.SetChatRank(oliver, "#general", "maya", ChatRankHalfop, now.Add(14*time.Second)); err != nil {
		t.Fatalf("halfop maya: %v", err)
	}
	if err := s.KickChatMember(maya, "#general", "arjun", "quiet", now.Add(15*time.Second)); err != nil {
		t.Fatalf("halfop kick: %v", err)
	}
	if err := s.SetChatBan(maya, "#general", "arjun", true, now.Add(16*time.Second)); !errors.Is(err, ErrChatPrivileges) {
		t.Fatalf("halfop ban = %v, want ErrChatPrivileges", err)
	}
	if err := s.SetChatBan(oliver, "#general", "arjun", true, now.Add(17*time.Second)); err != nil {
		t.Fatalf("op ban: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#general", "", now.Add(18*time.Second)); !errors.Is(err, ErrChatBanned) {
		t.Fatalf("banned join = %v, want ErrChatBanned", err)
	}

	// Keys gate joins.
	if err := s.SetChatBan(oliver, "#general", "arjun", false, now.Add(19*time.Second)); err != nil {
		t.Fatalf("unban arjun: %v", err)
	}
	if err := s.SetChatKey(oliver, "#general", "secret", now.Add(19*time.Second)); err != nil {
		t.Fatalf("set key: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#general", "wrong", now.Add(20*time.Second)); !errors.Is(err, ErrChatBadKey) {
		t.Fatalf("bad key join = %v, want ErrChatBadKey", err)
	}

	channels, err := s.ListChatChannels(maya)
	if err != nil || len(channels) != 1 || channels[0].Name != "#general" {
		t.Fatalf("maya channels = %+v, %v", channels, err)
	}
	if channels[0].UnreadCount == 0 {
		t.Fatalf("maya unread = 0, want unread messages")
	}
	state, _ = s.ChatChannelState(maya, "#general")
	if len(state.Messages) == 0 {
		t.Fatal("maya channel state has no messages")
	}
	if err := s.MarkChatRead(maya, "#general", state.Messages[len(state.Messages)-1].ID); err != nil {
		t.Fatalf("MarkChatRead: %v", err)
	}
	channels, _ = s.ListChatChannels(maya)
	if channels[0].UnreadCount != 0 {
		t.Fatalf("unread after mark read = %d", channels[0].UnreadCount)
	}

	// Founder parting promotes the highest remaining rank.
	if err := s.PartChatChannel(oliver, "#general", now.Add(21*time.Second)); err != nil {
		t.Fatalf("PartChatChannel: %v", err)
	}
	state, err = s.ChatChannelState(maya, "#general")
	if err != nil {
		t.Fatalf("state after founder part: %v", err)
	}
	if state.Members[0].Username != "maya" || state.Members[0].Rank != ChatRankFounder {
		t.Fatalf("promoted member = %+v", state.Members)
	}
}

func TestChatRevokeInvite(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	arjun := insertUser(t, s.DB(), "arjun", false)

	if _, err := s.JoinChatChannel(oliver, "#secret", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#secret", "", now.Add(time.Second)); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if err := s.SetChatFlag(oliver, "#secret", "i", true, now.Add(2*time.Second)); err != nil {
		t.Fatalf("set +i: %v", err)
	}
	if err := s.InviteChatUser(maya, "#secret", "arjun", now.Add(3*time.Second)); err != nil {
		t.Fatalf("maya invite: %v", err)
	}
	if err := s.RevokeChatInvite(maya, "#secret", "arjun", now.Add(4*time.Second)); !errors.Is(err, ErrChatPrivileges) {
		t.Fatalf("member revoke = %v, want ErrChatPrivileges", err)
	}
	if err := s.RevokeChatInvite(oliver, "#secret", "nobody", now.Add(5*time.Second)); !errors.Is(err, ErrChatUserNotFound) {
		t.Fatalf("unknown user revoke = %v, want ErrChatUserNotFound", err)
	}
	if err := s.RevokeChatInvite(oliver, "#secret", "arjun", now.Add(6*time.Second)); err != nil {
		t.Fatalf("op revoke: %v", err)
	}
	state, err := s.ChatChannelState(oliver, "#secret")
	if err != nil {
		t.Fatalf("state after revoke: %v", err)
	}
	if len(state.Invites) != 0 {
		t.Fatalf("invites after revoke = %v", state.Invites)
	}
	if _, err := s.JoinChatChannel(arjun, "#secret", "", now.Add(7*time.Second)); !errors.Is(err, ErrChatInviteOnly) {
		t.Fatalf("revoked join = %v, want ErrChatInviteOnly", err)
	}
	if err := s.RevokeChatInvite(oliver, "#secret", "arjun", now.Add(8*time.Second)); !errors.Is(err, ErrChatInviteNotFound) {
		t.Fatalf("second revoke = %v, want ErrChatInviteNotFound", err)
	}
	last := state.Messages[len(state.Messages)-1]
	if last.Kind != "system" || !strings.Contains(last.Body, "oliver revoked invite for arjun") {
		t.Fatalf("revoke system message = %+v", last)
	}
}

func TestChatListTracksUnreadMentions(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)

	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now.Add(time.Second)); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if _, err := s.PostChatMessage(maya, "#general", "msg", "hello @oliver", now.Add(2*time.Second)); err != nil {
		t.Fatalf("mention post: %v", err)
	}
	if _, err := s.PostChatMessage(maya, "#general", "msg", "email maya@oliver.dev is not a mention", now.Add(3*time.Second)); err != nil {
		t.Fatalf("non-mention post: %v", err)
	}
	last, err := s.PostChatMessage(maya, "#general", "msg", "@oliver second", now.Add(4*time.Second))
	if err != nil {
		t.Fatalf("second mention post: %v", err)
	}

	channels, err := s.ListChatChannels(oliver)
	if err != nil {
		t.Fatalf("ListChatChannels: %v", err)
	}
	if len(channels) != 1 || channels[0].MentionCount != 2 || channels[0].UnreadCount != 4 {
		t.Fatalf("channels = %+v", channels)
	}
	if err := s.MarkChatRead(oliver, "#general", last.ID); err != nil {
		t.Fatalf("MarkChatRead: %v", err)
	}
	channels, err = s.ListChatChannels(oliver)
	if err != nil {
		t.Fatalf("ListChatChannels after read: %v", err)
	}
	if channels[0].MentionCount != 0 || channels[0].UnreadCount != 0 {
		t.Fatalf("after read channels = %+v", channels)
	}
}

func TestChatFTSSearchTracksChangesAndMembership(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	arjun := insertUser(t, s.DB(), "arjun", false)

	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#private", "", now); err != nil {
		t.Fatalf("arjun join: %v", err)
	}
	msg, err := s.PostChatMessage(maya, "#general", "msg", "a searchable phrase at a café", now.Add(time.Second))
	if err != nil {
		t.Fatalf("PostChatMessage: %v", err)
	}

	hits, err := s.SearchChatMessages(oliver, "searchable")
	if err != nil || len(hits) != 1 || hits[0].ChannelName != "#general" || hits[0].Username != "maya" {
		t.Fatalf("SearchChatMessages = %+v, %v", hits, err)
	}
	if !strings.Contains(hits[0].Snippet, "searchable") {
		t.Fatalf("snippet = %q", hits[0].Snippet)
	}
	if hits, err := s.SearchChatMessages(oliver, "cafe"); err != nil || len(hits) != 1 {
		t.Fatalf("diacritic search = %+v, %v", hits, err)
	}
	if hits, err := s.SearchChatMessages(arjun, "searchable"); err != nil || len(hits) != 0 {
		t.Fatalf("non-member search = %+v, %v", hits, err)
	}
	if hits, err := s.SearchChatMessages(oliver, `"; DROP TABLE chat_messages; --`); err != nil || len(hits) != 0 {
		t.Fatalf("hostile query = %+v, %v", hits, err)
	}

	if _, err := s.DB().Exec(`UPDATE chat_messages SET body = ? WHERE id = ?`, "replacement body", msg.ID); err != nil {
		t.Fatalf("update chat message: %v", err)
	}
	if hits, err := s.SearchChatMessages(oliver, "searchable"); err != nil || len(hits) != 0 {
		t.Fatalf("old body still searchable = %+v, %v", hits, err)
	}
	if hits, err := s.SearchChatMessages(oliver, "replacement"); err != nil || len(hits) != 1 {
		t.Fatalf("new body search = %+v, %v", hits, err)
	}
	if _, err := s.DB().Exec(`INSERT INTO chat_message_fts(chat_message_fts) VALUES('rebuild')`); err != nil {
		t.Fatalf("rebuild chat fts: %v", err)
	}
	if hits, err := s.SearchChatMessages(oliver, "replacement"); err != nil || len(hits) != 1 {
		t.Fatalf("search after rebuild = %+v, %v", hits, err)
	}
	if _, err := s.DB().Exec(`DELETE FROM chat_messages WHERE id = ?`, msg.ID); err != nil {
		t.Fatalf("delete chat message: %v", err)
	}
	if hits, err := s.SearchChatMessages(oliver, "replacement"); err != nil || len(hits) != 0 {
		t.Fatalf("deleted message still searchable = %+v, %v", hits, err)
	}
}

func TestChatDirectoryMembersInvitesAndSharedChannels(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	arjun := insertUser(t, s.DB(), "arjun", false)

	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join general: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now); err != nil {
		t.Fatalf("maya join general: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#dev", "", now); err != nil {
		t.Fatalf("maya join dev: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#secret", "", now); err != nil {
		t.Fatalf("arjun join secret: %v", err)
	}
	if err := s.SetChatFlag(arjun, "#secret", "i", true, now); err != nil {
		t.Fatalf("set +i: %v", err)
	}
	if err := s.InviteChatUser(arjun, "#secret", "maya", now); err != nil {
		t.Fatalf("invite maya: %v", err)
	}
	if err := s.SetChatBan(arjun, "#secret", "oliver", true, now); err != nil {
		t.Fatalf("ban oliver: %v", err)
	}
	if err := s.SetChatTopic(oliver, "#general", "lounge", now); err != nil {
		t.Fatalf("set topic: %v", err)
	}

	dir, err := s.ListChatDirectory()
	if err != nil {
		t.Fatalf("ListChatDirectory: %v", err)
	}
	if len(dir) != 3 {
		t.Fatalf("directory = %+v", dir)
	}
	byName := map[string]ChatDirectoryEntry{}
	for _, e := range dir {
		byName[e.Name] = e
	}
	if e := byName["#general"]; e.MemberCount != 2 || e.Topic != "lounge" || e.Modes != "" {
		t.Fatalf("general entry = %+v", e)
	}
	if e := byName["#secret"]; e.MemberCount != 1 || !e.InviteOnly || e.Modes != "+i" {
		t.Fatalf("secret entry = %+v", e)
	}

	members, err := s.ChatChannelMembers("#general")
	if err != nil || len(members) != 2 || members[0].Username != "oliver" || members[0].Rank != ChatRankFounder {
		t.Fatalf("ChatChannelMembers = %+v, %v", members, err)
	}
	state, err := s.ChatChannelState(arjun, "#secret")
	if err != nil || len(state.Invites) != 1 || state.Invites[0] != "maya" || len(state.Bans) != 1 || state.Bans[0] != "oliver" {
		t.Fatalf("secret state = %+v, %v", state, err)
	}
	if _, err := s.JoinChatChannel(oliver, "@maya", "", now.Add(20*time.Second)); err != nil {
		t.Fatalf("oliver DM maya: %v", err)
	}
	shared, err := s.SharedChatChannels(oliver, "maya")
	if err != nil || len(shared) != 1 || shared[0] != "#general" {
		t.Fatalf("SharedChatChannels = %v, %v", shared, err)
	}
	if _, err := s.SharedChatChannels(oliver, "nobody"); !errors.Is(err, ErrChatUserNotFound) {
		t.Fatalf("unknown target err = %v", err)
	}
}

func TestChatBanRemovesMembershipAndBlocksPosting(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if err := s.SetChatBan(oliver, "#general", "maya", true, now.Add(time.Second)); err != nil {
		t.Fatalf("SetChatBan: %v", err)
	}
	members, err := s.ChatChannelMembers("#general")
	if err != nil {
		t.Fatalf("ChatChannelMembers: %v", err)
	}
	for _, m := range members {
		if m.Username == "maya" {
			t.Fatalf("banned member still in channel: %+v", members)
		}
	}
	if _, err := s.PostChatMessage(maya, "#general", "msg", "still here", now.Add(2*time.Second)); !errors.Is(err, ErrChatNotMember) && !errors.Is(err, ErrChatBanned) {
		t.Fatalf("banned post err = %v, want ErrChatNotMember or ErrChatBanned", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now.Add(3*time.Second)); !errors.Is(err, ErrChatBanned) {
		t.Fatalf("banned rejoin err = %v, want ErrChatBanned", err)
	}
}

func TestChatChannelMembersForUserProtectsPrivateChannels(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	if _, err := s.JoinChatChannel(oliver, "#secret", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if err := s.SetChatFlag(oliver, "#secret", "i", true, now); err != nil {
		t.Fatalf("set +i: %v", err)
	}
	if _, err := s.ChatChannelMembersForUser(oliver, "#secret"); err != nil {
		t.Fatalf("member ChatChannelMembersForUser: %v", err)
	}
	if _, err := s.ChatChannelMembersForUser(maya, "#secret"); !errors.Is(err, ErrChatNotMember) {
		t.Fatalf("non-member ChatChannelMembersForUser err = %v, want ErrChatNotMember", err)
	}
}

func TestExportChatChannelAndDemoSeed(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)

	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.PostChatMessage(oliver, "#general", "msg", "hello export", now.Add(time.Second)); err != nil {
		t.Fatalf("post: %v", err)
	}
	ch, msgs, err := s.ExportChatChannel(oliver, "#general")
	if err != nil || ch.Name != "#general" || len(msgs) < 2 || msgs[len(msgs)-1].Body != "hello export" {
		t.Fatalf("ExportChatChannel = %+v, %+v, %v", ch, msgs, err)
	}
	if _, _, err := s.ExportChatChannel(maya, "#general"); !errors.Is(err, ErrChatNotMember) {
		t.Fatalf("non-member export err = %v, want ErrChatNotMember", err)
	}

	s2 := openTestStore(t)
	owner := insertUser(t, s2.DB(), "oliver", true)
	seeded, err := s2.SeedDemoChat(owner, now)
	if err != nil || !seeded {
		t.Fatalf("SeedDemoChat = %v, %v", seeded, err)
	}
	if seeded, err := s2.SeedDemoChat(owner, now); err != nil || seeded {
		t.Fatalf("second SeedDemoChat = %v, %v", seeded, err)
	}
	dir, err := s2.ListChatDirectory()
	if err != nil || len(dir) != 2 {
		t.Fatalf("demo directory = %+v, %v", dir, err)
	}
	_, demoMsgs, err := s2.ExportChatChannel(owner, "#general")
	if err != nil || len(demoMsgs) < 4 {
		t.Fatalf("demo export = %+v, %v", demoMsgs, err)
	}
}

func TestChatDirectMessagesPrivacyAndHistory(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	arjun := insertUser(t, s.DB(), "arjun", false)

	state, err := s.JoinChatChannel(oliver, "@maya", "", now)
	if err != nil {
		t.Fatalf("JoinChatChannel @maya: %v", err)
	}
	if state.Channel.Name != "@maya" || state.Channel.Kind != "dm" || len(state.Members) != 2 {
		t.Fatalf("DM state = %+v", state)
	}
	if _, err := s.PostChatMessage(oliver, "@maya", "msg", "hey maya", now.Add(time.Second)); err != nil {
		t.Fatalf("DM post: %v", err)
	}
	mayaState, err := s.ChatChannelState(maya, "@oliver")
	if err != nil || len(mayaState.Messages) != 1 || mayaState.Messages[0].Body != "hey maya" || mayaState.Channel.Name != "@oliver" {
		t.Fatalf("maya DM state = %+v, %v", mayaState, err)
	}
	channels, err := s.ListChatChannels(maya)
	if err != nil || len(channels) != 1 || channels[0].Name != "@oliver" || channels[0].UnreadCount != 1 || channels[0].Kind != "dm" {
		t.Fatalf("maya channels = %+v, %v", channels, err)
	}
	if _, err := s.PostChatMessage(maya, "@oliver", "msg", "hi oliver", now.Add(2*time.Second)); err != nil {
		t.Fatalf("maya DM reply: %v", err)
	}
	if err := s.MarkChatRead(oliver, "@maya", 99); err != nil {
		t.Fatalf("MarkChatRead DM: %v", err)
	}
	oliverChannels, err := s.ListChatChannels(oliver)
	if err != nil || len(oliverChannels) != 1 || oliverChannels[0].UnreadCount != 0 {
		t.Fatalf("oliver channels = %+v, %v", oliverChannels, err)
	}

	// Another user gets their own separate DM with maya and cannot read this one.
	if arjunChannels, err := s.ListChatChannels(arjun); err != nil || len(arjunChannels) != 0 {
		t.Fatalf("arjun channels before query = %+v, %v", arjunChannels, err)
	}
	if _, err := s.PostChatMessage(arjun, "@maya", "msg", "hi from arjun", now.Add(3*time.Second)); err != nil {
		t.Fatalf("arjun DM: %v", err)
	}
	mayaChannels, err := s.ListChatChannels(maya)
	if err != nil || len(mayaChannels) != 2 {
		t.Fatalf("maya channels after arjun = %+v, %v", mayaChannels, err)
	}
	if _, _, err := s.ExportChatChannel(arjun, "dm:1:2"); err == nil {
		t.Fatal("canonical DM name should not be addressable")
	}
	if _, err := s.JoinChatChannel(oliver, "@oliver", "", now); err == nil || !strings.Contains(err.Error(), "can't message yourself") {
		t.Fatalf("self DM err = %v", err)
	}
	if err := s.SetChatTopic(oliver, "@maya", "nope", now); err == nil || !strings.Contains(err.Error(), "direct messages") {
		t.Fatalf("DM topic err = %v", err)
	}
	if err := s.SetChatFlag(oliver, "@maya", "m", true, now); err == nil || !strings.Contains(err.Error(), "direct messages") {
		t.Fatalf("DM mode err = %v", err)
	}
	if err := s.SetChatBan(oliver, "@maya", "x", true, now); err == nil || !strings.Contains(err.Error(), "direct messages") {
		t.Fatalf("DM ban err = %v", err)
	}

	hits, err := s.SearchChatMessages(oliver, "hey maya")
	if err != nil || len(hits) != 1 || hits[0].ChannelName != "@maya" {
		t.Fatalf("DM search = %+v, %v", hits, err)
	}
	ch, msgs, err := s.ExportChatChannel(oliver, "@maya")
	if err != nil || ch.Name != "@maya" || len(msgs) != 2 {
		t.Fatalf("DM export = %+v, %+v, %v", ch, msgs, err)
	}
}

func TestChatMessageEditDeleteAuditAndPermissions(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	arjun := insertUser(t, s.DB(), "arjun", false)

	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	if _, err := s.JoinChatChannel(arjun, "#general", "", now); err != nil {
		t.Fatalf("arjun join: %v", err)
	}
	msg, err := s.PostChatMessage(maya, "#general", "msg", "original phrase", now.Add(time.Second))
	if err != nil {
		t.Fatalf("post: %v", err)
	}

	if _, err := s.EditChatMessage(arjun, msg.ID, "hijack", now.Add(2*time.Second)); !errors.Is(err, ErrChatPrivileges) {
		t.Fatalf("arjun edit err = %v, want ErrChatPrivileges", err)
	}
	edited, err := s.EditChatMessage(maya, msg.ID, "updated unique", now.Add(3*time.Second))
	if err != nil || edited.Body != "updated unique" || edited.EditedAt.IsZero() {
		t.Fatalf("author edit = %+v, %v", edited, err)
	}
	audit, err := s.ChatMessageAudit(msg.ID)
	if err != nil || len(audit) != 1 || audit[0].Action != "edit" || audit[0].OldBody != "original phrase" || audit[0].NewBody != "updated unique" || audit[0].Actor != "maya" {
		t.Fatalf("audit after edit = %+v, %v", audit, err)
	}
	if hits, err := s.SearchChatMessages(oliver, "original"); err != nil || len(hits) != 0 {
		t.Fatalf("old body search = %+v, %v", hits, err)
	}
	if hits, err := s.SearchChatMessages(oliver, "updated"); err != nil || len(hits) != 1 {
		t.Fatalf("new body search = %+v, %v", hits, err)
	}

	if _, err := s.EditChatMessage(oliver, msg.ID, "op cleanup", now.Add(4*time.Second)); err != nil {
		t.Fatalf("op edit: %v", err)
	}
	if err := s.DeleteChatMessage(arjun, msg.ID, now.Add(5*time.Second)); !errors.Is(err, ErrChatPrivileges) {
		t.Fatalf("arjun delete err = %v, want ErrChatPrivileges", err)
	}
	if err := s.DeleteChatMessage(maya, msg.ID, now.Add(6*time.Second)); err != nil {
		t.Fatalf("author delete: %v", err)
	}
	state, err := s.ChatChannelState(oliver, "#general")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	foundDeleted := false
	for _, m := range state.Messages {
		if m.ID == msg.ID {
			foundDeleted = true
			if m.Body != "[deleted]" || m.DeletedAt.IsZero() {
				t.Fatalf("deleted message = %+v", m)
			}
		}
	}
	if !foundDeleted {
		t.Fatal("deleted message missing from state")
	}
	if hits, err := s.SearchChatMessages(oliver, "cleanup"); err != nil || len(hits) != 0 {
		t.Fatalf("deleted body still searchable = %+v, %v", hits, err)
	}
	audit, err = s.ChatMessageAudit(msg.ID)
	if err != nil || len(audit) != 3 || audit[1].Action != "edit" || audit[1].Actor != "oliver" || audit[2].Action != "delete" || audit[2].OldBody != "op cleanup" {
		t.Fatalf("audit after delete = %+v, %v", audit, err)
	}
	if err := s.DeleteChatMessage(maya, msg.ID, now.Add(7*time.Second)); err == nil || !strings.Contains(err.Error(), "already deleted") {
		t.Fatalf("second delete err = %v", err)
	}
	if _, err := s.EditChatMessage(maya, msg.ID, "too late", now.Add(8*time.Second)); err == nil || !strings.Contains(err.Error(), "deleted") {
		t.Fatalf("edit deleted err = %v", err)
	}

	// In a DM only the author can edit; there are no channel ops.
	dm, err := s.PostChatMessage(maya, "@oliver", "msg", "dm secret", now.Add(9*time.Second))
	if err != nil {
		t.Fatalf("DM post: %v", err)
	}
	if _, err := s.EditChatMessage(oliver, dm.ID, "changed by peer", now.Add(10*time.Second)); !errors.Is(err, ErrChatPrivileges) {
		t.Fatalf("peer DM edit err = %v, want ErrChatPrivileges", err)
	}
	if _, err := s.EditChatMessage(maya, dm.ID, "changed by author", now.Add(11*time.Second)); err != nil {
		t.Fatalf("author DM edit: %v", err)
	}
}

func TestChatRateLimitAndDuplicateSuppression(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("join: %v", err)
	}
	for i := 0; i < ChatMessagesPerMinute; i++ {
		if _, err := s.PostChatMessage(oliver, "#general", "msg", fmt.Sprintf("message %d", i), now); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	if _, err := s.PostChatMessage(oliver, "#general", "msg", "one too many", now); !errors.Is(err, ErrChatRateLimited) {
		t.Fatalf("rate limit err = %v, want ErrChatRateLimited", err)
	}
	later := now.Add(time.Minute + time.Second)
	if _, err := s.PostChatMessage(oliver, "#general", "msg", "after cooling down", later); err != nil {
		t.Fatalf("post after minute: %v", err)
	}
	if _, err := s.PostChatMessage(oliver, "#general", "msg", "after cooling down", later.Add(time.Second)); !errors.Is(err, ErrChatDuplicate) {
		t.Fatalf("duplicate err = %v, want ErrChatDuplicate", err)
	}
	if _, err := s.PostChatMessage(oliver, "#general", "msg", "something different", later.Add(2*time.Second)); err != nil {
		t.Fatalf("different message: %v", err)
	}
	if _, err := s.PostChatMessage(oliver, "#general", "msg", "something different", later.Add(2*time.Second+ChatDuplicateWindow)); err != nil {
		t.Fatalf("same message after window: %v", err)
	}
}

func TestChatHistoryPagination(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	state, err := s.JoinChatChannel(oliver, "#general", "", now)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	chID := state.Channel.ID
	for i := 0; i < 130; i++ {
		if _, err := s.DB().Exec(
			`INSERT INTO chat_messages (channel_id, user_id, kind, body, created_at) VALUES (?, ?, 'msg', ?, ?)`,
			chID, oliver, fmt.Sprintf("history %d", i), now.Unix()+int64(i+1),
		); err != nil {
			t.Fatalf("insert history %d: %v", i, err)
		}
	}
	latest, err := s.ChatChannelState(oliver, "#general")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if len(latest.Messages) != 100 || !latest.HasMore {
		t.Fatalf("latest page len=%d hasMore=%v", len(latest.Messages), latest.HasMore)
	}
	seen := map[int64]bool{}
	for _, m := range latest.Messages {
		seen[m.ID] = true
	}
	before := latest.Messages[0].ID
	gotOlder := 0
	pages := 0
	for {
		page, hasMore, err := s.ChatMessagesBefore(oliver, "#general", before, 10)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		if len(page) == 0 {
			break
		}
		for _, m := range page {
			if seen[m.ID] {
				t.Fatalf("duplicate message %d across pages", m.ID)
			}
			seen[m.ID] = true
			gotOlder++
		}
		before = page[0].ID
		if !hasMore {
			break
		}
	}
	if gotOlder != 31 || pages != 4 {
		t.Fatalf("older messages=%d pages=%d, want 31 across 4 pages", gotOlder, pages)
	}
	if _, _, err := s.ChatMessagesBefore(maya, "#general", latest.Messages[0].ID, 10); !errors.Is(err, ErrChatNotMember) {
		t.Fatalf("non-member older page err = %v", err)
	}
}

func TestChatRepliesAndValidation(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("oliver join: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#general", "", now); err != nil {
		t.Fatalf("maya join: %v", err)
	}
	original, err := s.PostChatMessage(maya, "#general", "msg", "original message", now.Add(time.Second))
	if err != nil {
		t.Fatalf("post original: %v", err)
	}
	reply, err := s.PostChatReply(oliver, "#general", "msg", "quoted reply", original.ID, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("PostChatReply: %v", err)
	}
	if reply.ReplyToID != original.ID || reply.ReplyToUsername != "maya" || reply.ReplyToSnippet != "original message" {
		t.Fatalf("reply = %+v", reply)
	}
	state, err := s.ChatChannelState(oliver, "#general")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	found := false
	for _, m := range state.Messages {
		if m.ID == reply.ID {
			found = true
			if m.ReplyToID != original.ID || m.ReplyToUsername != "maya" || m.ReplyToSnippet != "original message" {
				t.Fatalf("state reply = %+v", m)
			}
		}
	}
	if !found {
		t.Fatal("reply missing from state")
	}
	ch, exported, err := s.ExportChatChannel(oliver, "#general")
	if err != nil || ch.Name != "#general" {
		t.Fatalf("export = %+v, %v", ch, err)
	}
	found = false
	for _, m := range exported {
		if m.ID == reply.ID && m.ReplyToID == original.ID && m.ReplyToSnippet == "original message" {
			found = true
		}
	}
	if !found {
		t.Fatalf("reply missing from export: %+v", exported)
	}

	if _, err := s.PostChatReply(oliver, "#general", "msg", "missing", 99999, now); !errors.Is(err, ErrChatMessageNotFound) {
		t.Fatalf("missing reply target err = %v", err)
	}
	if _, err := s.JoinChatChannel(oliver, "#dev", "", now); err != nil {
		t.Fatalf("join dev: %v", err)
	}
	if _, err := s.PostChatReply(oliver, "#dev", "msg", "cross channel", original.ID, now); err == nil || !strings.Contains(err.Error(), "another channel") {
		t.Fatalf("cross-channel reply err = %v", err)
	}
	if err := s.DeleteChatMessage(maya, original.ID, now.Add(3*time.Second)); err != nil {
		t.Fatalf("delete original: %v", err)
	}
	if _, err := s.PostChatReply(oliver, "#general", "msg", "too late", original.ID, now.Add(4*time.Second)); err == nil || !strings.Contains(err.Error(), "deleted") {
		t.Fatalf("reply to deleted err = %v", err)
	}
}
