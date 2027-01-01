package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func unreadTestThreads() []Thread {
	return []Thread{
		{
			ID: "1", FromName: "Maya Chen", FromEmail: "maya@chen.dev",
			Subject: "Re: ssh email demo", Time: "20m", Unread: true, UnreadCount: 2,
			Messages: []Message{
				{ID: "11", FromName: "Maya Chen", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "Dec 31 · 17:40", Body: "first question", Status: "received", Unread: true},
				{ID: "12", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "maya@chen.dev", Date: "Dec 31 · 17:41", Body: "first answer", Status: "sent"},
				{ID: "13", FromName: "Maya Chen", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "Dec 31 · 17:42", Body: "second question", Status: "received", Unread: true},
			},
		},
		{
			ID: "2", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes",
			Subject: "invite code", Time: "18m", Unread: true, UnreadCount: 1,
			Messages: []Message{
				{ID: "21", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes", To: "oliver@shmail.test", Date: "Dec 31 · 17:45", Body: "can I get one?", Status: "received", Unread: true},
			},
		},
		{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "maya@chen.dev",
			Subject: "read thread", Time: "10m",
			Messages: []Message{
				{ID: "31", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "maya@chen.dev", Date: "Dec 31 · 17:50", Body: "done", Status: "sent"},
			},
		},
	}
}

func TestPreviewShowsMessageUnreadMarkersAndThreadToggle(t *testing.T) {
	backend := &fakeInboxBackend{threads: unreadTestThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	if nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 10}); nm != nil {
		m = nm.(Model)
	}
	if m.threads[0].UnreadCount != 2 {
		t.Fatalf("initial unread count = %d, want 2", m.threads[0].UnreadCount)
	}
	view := ansi.Strip(m.View().Content)
	if strings.Count(view, "unread") < 2 {
		t.Fatalf("%s", "preview should mark two unread messages:"+string(rune(10))+view)
	}

	// Thread-level u clears all message markers and persists read.
	m, cmd := press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Unread || m.threads[0].UnreadCount != 0 || countUnreadMessages(m.threads[0]) != 0 {
		t.Fatalf("after read: unread=%v count=%d markers=%d", m.threads[0].Unread, m.threads[0].UnreadCount, countUnreadMessages(m.threads[0]))
	}
	if len(backend.unreadCall) != 1 || backend.unreadCall[0] != "1:read" {
		t.Fatalf("unread calls = %v", backend.unreadCall)
	}
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "● unread") {
		t.Fatalf("%s", "read thread still shows unread marker:"+string(rune(10))+view)
	}

	// Marking the thread unread marks only the newest inbound message.
	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if !m.threads[0].Unread || m.threads[0].UnreadCount != 1 || countUnreadMessages(m.threads[0]) != 1 {
		t.Fatalf("after unread: unread=%v count=%d markers=%d", m.threads[0].Unread, m.threads[0].UnreadCount, countUnreadMessages(m.threads[0]))
	}
	if m.threads[0].Messages[0].Unread || !m.threads[0].Messages[2].Unread {
		t.Fatalf("only newest inbound should be unread: %+v", m.threads[0].Messages)
	}
	if len(backend.unreadCall) != 2 || backend.unreadCall[1] != "1:unread" {
		t.Fatalf("unread calls = %v", backend.unreadCall)
	}

	// Opening clears the markers; toggling in preview flips one message.
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.focus != focusPreview || m.threads[0].Unread || countUnreadMessages(m.threads[0]) != 0 {
		t.Fatalf("after open focus=%v unread=%v markers=%d", m.focus, m.threads[0].Unread, countUnreadMessages(m.threads[0]))
	}
	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if !m.threads[0].Messages[0].Unread || m.threads[0].UnreadCount != 1 || !m.threads[0].Unread {
		t.Fatalf("message toggle unread: thread=%+v", m.threads[0])
	}
	if len(backend.messageUnreadCalls) != 1 || backend.messageUnreadCalls[0] != "1:11:unread" {
		t.Fatalf("message unread calls = %v", backend.messageUnreadCalls)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "unread") {
		t.Fatal("preview missing unread marker after toggling")
	}
	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Messages[0].Unread || m.threads[0].UnreadCount != 0 || m.threads[0].Unread {
		t.Fatalf("message toggle read: thread=%+v", m.threads[0])
	}
	if len(backend.messageUnreadCalls) != 2 || backend.messageUnreadCalls[1] != "1:11:read" {
		t.Fatalf("message unread calls = %v", backend.messageUnreadCalls)
	}

	// Moving to the outbound message and pressing u refuses to mark it unread.
	m, _ = press(t, m, "]")
	m, _ = press(t, m, "u")
	if !m.toastErr || !strings.Contains(m.toast, "Only incoming mail") {
		t.Fatalf("outbound message toggle toast=%q err=%v", m.toast, m.toastErr)
	}
	if len(backend.messageUnreadCalls) != 2 {
		t.Fatalf("outbound toggle called backend: %v", backend.messageUnreadCalls)
	}

	// A persistence failure reverts the optimistic marker.
	m, _ = press(t, m, "[")
	backend.messageUnreadErr = errors.New("db down")
	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Messages[0].Unread || m.threads[0].UnreadCount != 0 || m.threads[0].Unread {
		t.Fatalf("failed message toggle did not revert: %+v", m.threads[0])
	}
	if !m.toastErr || !strings.Contains(m.toast, "Couldn't update read state") {
		t.Fatalf("error toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestFirstUnreadJumpAndCommand(t *testing.T) {
	threads := unreadTestThreads()
	// Make the first inbound message read so the first unread is message 2.
	threads[0].Messages[0].Unread = false
	threads[0].UnreadCount = 1
	backend := &fakeInboxBackend{threads: threads}
	m := newLiveInbox(t, backend, liveAccount(true))
	if nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 10}); nm != nil {
		m = nm.(Model)
	}
	m.selected = 2
	m.focus = focusList
	m.refreshPreview()
	if m.threads[m.selectedThreadIdx()].Unread {
		t.Fatal("test setup should start on the read thread")
	}

	m, _ = press(t, m, "N")
	if got := m.threads[m.selectedThreadIdx()].ID; got != "1" {
		t.Fatalf("N selected thread %q, want 1", got)
	}
	if m.focus != focusList {
		t.Fatalf("N focus = %v, want list", m.focus)
	}
	if len(m.previewMsgLines) < 3 || m.viewport.YOffset() != m.previewMsgLines[2] {
		t.Fatalf("N viewport offset = %d, want first unread message line %v", m.viewport.YOffset(), m.previewMsgLines)
	}

	// :first-unread from the last thread jumps back to the first unread.
	m, _ = press(t, m, "G")
	if m.selectedThreadIdx() != 2 {
		t.Fatalf("G selected %d, want 2", m.selectedThreadIdx())
	}
	m, _ = press(t, m, ":", "f", "i", "r", "s", "t", "-", "u", "n", "r", "e", "a", "d", "enter")
	if got := m.threads[m.selectedThreadIdx()].ID; got != "1" {
		t.Fatalf(":first-unread selected thread %q, want 1", got)
	}
	if m.modal != modalNone {
		t.Fatalf("modal after :first-unread = %v", m.modal)
	}

	// With nothing unread, N reports it.
	m, cmd := press(t, m, ":", "r", "e", "a", "d", "-", "a", "l", "l", "enter")
	m = settleCmd(t, m, cmd)
	if m.unreadCount() != 0 {
		t.Fatalf("unread count after read-all = %d, want 0", m.unreadCount())
	}
	m, cmd = press(t, m, "N")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(m.toast, "No unread conversations") {
		t.Fatalf("N with nothing unread toast = %q", m.toast)
	}
}
