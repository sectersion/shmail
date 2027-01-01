package main

import (
	"strings"
	"testing"
	"time"
)

func waitUntil(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", desc)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestTwoSSHClientsChatPresenceUnreadAndReconnect(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	oliverSigner, oliverFP := newClientKey(t)
	mayaSigner, mayaFP := newClientKey(t)
	now := time.Now()
	oliver, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(oliverFP), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	if err := st.AddKey(maya.ID, testKeyInput(mayaFP), now); err != nil {
		t.Fatalf("AddKey maya: %v", err)
	}

	oliverSess := dialSession(t, addr, cfg.Owner, oliverSigner)
	mayaSess := dialSession(t, addr, "maya", mayaSigner)
	oliverSess.waitFor("connected")
	mayaSess.waitFor("connected")
	waitUntil(t, 5*time.Second, "both SSH sessions registered in presence", func() bool {
		return activePresence.UserStatus(cfg.Owner).Sessions == 1 && activePresence.UserStatus("maya").Sessions == 1
	})

	oliverSess.send(":irc\r")
	mayaSess.send(":irc\r")
	oliverSess.waitFor("channels")
	mayaSess.waitFor("channels")
	waitUntil(t, 5*time.Second, "both clients joined #general", func() bool {
		members, err := st.ChatChannelMembers("#general")
		return err == nil && len(members) == 2
	})
	oliverSess.waitFor("#general")
	mayaSess.waitFor("#general")

	oliverSess.send("hello from oliver\r")
	oliverSess.waitFor("hello from oliver")
	mayaSess.waitFor("hello from oliver")

	// Maya moves to #dev; a mention in #general becomes an unread badge.
	mayaSess.send("/join #dev\r")
	mayaSess.waitFor("#dev")
	waitUntil(t, 5*time.Second, "maya joined #dev", func() bool {
		state, err := st.ChatChannelState(maya.ID, "#dev")
		return err == nil && len(state.Members) == 1
	})
	oliverSess.send("@maya ping from general\r")
	oliverSess.waitFor("@maya ping from general")
	mayaSess.waitFor("@1")
	waitUntil(t, 5*time.Second, "unread mention in #general for maya", func() bool {
		channels, err := st.ListChatChannels(maya.ID)
		if err != nil {
			return false
		}
		for _, ch := range channels {
			if ch.Name == "#general" && ch.UnreadCount > 0 && ch.MentionCount > 0 {
				return true
			}
		}
		return false
	})

	// Switching back loads the message and clears the unread count.
	mayaSess.send("/join #general\r")
	mayaSess.waitFor("ping from general")
	waitUntil(t, 5*time.Second, "#general marked read for maya", func() bool {
		channels, err := st.ListChatChannels(maya.ID)
		if err != nil {
			return false
		}
		for _, ch := range channels {
			if ch.Name == "#general" {
				return ch.UnreadCount == 0 && ch.MentionCount == 0
			}
		}
		return false
	})

	// Reconnecting drops the old session and restores presence + persisted chat.
	_ = mayaSess.client.Close()
	waitUntil(t, 5*time.Second, "maya session removed after disconnect", func() bool {
		return activePresence.UserStatus("maya").Sessions == 0
	})
	mayaSess = dialSession(t, addr, "maya", mayaSigner)
	mayaSess.waitFor("connected")
	waitUntil(t, 5*time.Second, "maya reconnected in presence", func() bool {
		return activePresence.UserStatus("maya").Sessions == 1
	})
	mayaSess.send(":irc\r")
	mayaSess.waitFor("channels")
	mayaSess.waitFor("#general")
	mayaSess.send("/join #general\r")
	mayaSess.waitFor("hello from oliver")
	mayaSess.waitFor("ping from general")

	// The registry still sees both accounts and the persisted messages.
	users := activePresence.Users()
	seen := map[string]bool{}
	for _, u := range users {
		seen[u.Username] = true
	}
	if !seen[cfg.Owner] || !seen["maya"] {
		t.Fatalf("presence users = %+v", users)
	}
	state, err := st.ChatChannelState(oliver.ID, "#general")
	if err != nil {
		t.Fatalf("ChatChannelState: %v", err)
	}
	var bodies []string
	for _, msg := range state.Messages {
		bodies = append(bodies, msg.Body)
	}
	joined := strings.Join(bodies, "\n")
	if !strings.Contains(joined, "hello from oliver") || !strings.Contains(joined, "ping from general") {
		t.Fatalf("#general history = %q", joined)
	}
}
