package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestMailUnreadNotificationsAndOptOut(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	if !m.mailNotifyInit || m.mailUnreadTotal != 1 {
		t.Fatalf("initial mail notify state init=%v total=%d", m.mailNotifyInit, m.mailUnreadTotal)
	}

	unread := append([]Thread(nil), backend.threads...)
	unread = append(unread, Thread{
		ID: "3", FromName: "New Sender", FromEmail: "new@example.com", Subject: "fresh mail",
		Time: "now", Unread: true,
		Messages: []Message{{FromName: "New Sender", FromEmail: "new@example.com", To: "oliver@shmail.test", Date: "now", Body: "hello"}},
	})
	nm, cmd := m.Update(threadsLoadedMsg{query: "", threads: unread, poll: true})
	m = nm.(Model)
	raw, ok := rawFromCmd(cmd)
	if !ok || !strings.HasPrefix(raw, "\x07") || !strings.Contains(raw, "2 unread") {
		t.Fatalf("new mail notification = %q, ok=%v", raw, ok)
	}
	if m.mailUnreadTotal != 2 {
		t.Fatalf("mailUnreadTotal = %d, want 2", m.mailUnreadTotal)
	}

	read := append([]Thread(nil), unread...)
	for i := range read {
		read[i].Unread = false
	}
	nm, cmd = m.Update(threadsLoadedMsg{query: "", threads: read, poll: true})
	m = nm.(Model)
	raw, ok = rawFromCmd(cmd)
	if !ok || strings.HasPrefix(raw, "\x07") || !strings.Contains(raw, "shmail · inbox") {
		t.Fatalf("read title update = %q, ok=%v", raw, ok)
	}

	m.account.NotificationsOff = true
	m.mailNotifyInit = true
	m.mailUnreadTotal = 0
	nm, cmd = m.Update(threadsLoadedMsg{query: "", threads: unread, poll: true})
	m = nm.(Model)
	if cmd != nil {
		t.Fatalf("notifications off should not notify: cmd=%v", cmd)
	}
}

func TestChatMentionNotificationOptOut(t *testing.T) {
	m, fake := newChatTestModel(t)
	m, cmd := press(t, m, ":", "i", "r", "c", "enter")
	m = settleCmd(t, m, cmd)
	m.account.NotificationsOff = true
	fake.channels[0].MentionCount = 5
	m.chat.mentionTotal = 2
	m.chat.mentionInit = true
	nm, cmd := m.finishChatChannels(chatChannelsMsg{channels: fake.channels})
	m = nm.(Model)
	if raw, ok := rawFromCmd(cmd); ok && strings.Contains(raw, "\x07") {
		t.Fatalf("chat bell should be disabled: %q", raw)
	}
}

func TestSettingsNotificationsToggle(t *testing.T) {
	backend := &fakeInboxBackend{
		threads:  liveThreads(),
		settings: SettingsInfo{DisplayName: "Oliver", Theme: "auto", NotificationsOff: true},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.settingsNotify.Value() != "off" {
		t.Fatalf("loaded notifications field = %q, want off", m.settingsNotify.Value())
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "terminal notifications") || !strings.Contains(view, "off") {
		t.Fatalf("settings view missing notifications field:\n%s", view)
	}

	m.settingsNotify.SetValue("on")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.saveSettingsCalls) != 1 || backend.saveSettingsCalls[0].NotificationsOff {
		t.Fatalf("save settings calls = %+v", backend.saveSettingsCalls)
	}
	if m.account.NotificationsOff || m.modal != modalNone {
		t.Fatalf("after enabling notifications account=%v modal=%v", m.account.NotificationsOff, m.modal)
	}

	m, cmd = press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	m.settingsNotify.SetValue("maybe")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSettings || !strings.Contains(m.settingsErr, "on or off") {
		t.Fatalf("invalid notifications modal=%v err=%q", m.modal, m.settingsErr)
	}
}
