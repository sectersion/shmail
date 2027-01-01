package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func spamReviewThreads() []Thread {
	ham := liveThreads()[0]
	spamThread := Thread{
		ID: "9", FromName: "Winner", FromEmail: "spam@evil.example",
		Subject: "claim your prize", Time: "5m", IsSpam: true,
		Messages: []Message{{
			FromName: "Winner", FromEmail: "spam@evil.example", To: "oliver@shmail.test",
			Date: "Dec 31, 2026 · 17:55", Body: "claim your prize", SpamScore: 80,
			SpamReason: "SPF failed; spam phrases: claim your prize",
		}},
	}
	second := Thread{
		ID: "10", FromName: "Deals", FromEmail: "deals@spam.example",
		Subject: "urgent offer", Time: "3m", IsSpam: true,
		Messages: []Message{{
			FromName: "Deals", FromEmail: "deals@spam.example", To: "oliver@shmail.test",
			Date: "Dec 31, 2026 · 17:58", Body: "urgent offer", SpamScore: 95,
			SpamReason: "SPF failed; spam phrases: urgent offer",
		}},
	}
	return []Thread{ham, liveThreads()[1], spamThread, second}
}

func TestSpamReviewTrainRestoreAndDelete(t *testing.T) {
	backend := &fakeInboxBackend{threads: spamReviewThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, ":", "s", "p", "a", "m", "-", "v", "i", "e", "w", "enter")
	m = settleCmd(t, m, cmd)
	if !m.spamView || len(m.threads) != 2 {
		t.Fatalf("spam view=%v threads=%d", m.spamView, len(m.threads))
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "r restore · d delete · s train spam") {
		t.Fatalf("spam review hint missing:\n%s", view)
	}

	// s trains the classifier on the selected spam thread without restoring it.
	m, cmd = press(t, m, "s")
	m = settleCmd(t, m, cmd)
	if len(backend.spamCalls) != 1 || backend.spamCalls[0] != "9:true" {
		t.Fatalf("train spam calls = %v", backend.spamCalls)
	}
	if m.toastErr || !strings.Contains(m.toast, "Trained classifier on this spam") {
		t.Fatalf("train toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 2 {
		t.Fatalf("training should keep thread in spam view: %+v", m.threads)
	}

	// r restores the selected spam thread to the inbox (trains ham).
	m, cmd = press(t, m, "r")
	m = settleCmd(t, m, cmd)
	if len(backend.spamCalls) != 2 || backend.spamCalls[1] != "9:false" {
		t.Fatalf("restore calls = %v", backend.spamCalls)
	}
	if m.toastErr || !strings.Contains(m.toast, "Restored to inbox") {
		t.Fatalf("restore toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 1 || m.threads[0].ID != "10" {
		t.Fatalf("spam view after restore = %+v", m.threads)
	}

	// d requires a second press before permanently deleting.
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.threadDeleteCalls) != 0 {
		t.Fatalf("first d should not delete: %v", backend.threadDeleteCalls)
	}
	if !strings.Contains(m.toast, "Press d again") {
		t.Fatalf("delete confirmation toast = %q", m.toast)
	}
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.threadDeleteCalls) != 1 || backend.threadDeleteCalls[0] != "10" {
		t.Fatalf("delete calls = %v", backend.threadDeleteCalls)
	}
	if len(m.threads) != 0 {
		t.Fatalf("spam view after delete = %+v", m.threads)
	}
	if m.toastErr || !strings.Contains(m.toast, "Deleted spam conversation") {
		t.Fatalf("delete toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestSpamReviewDeleteLabAndErrors(t *testing.T) {
	m := newTestLab(120, 34)
	for i := range m.threads {
		m.threads[i].IsSpam = false
	}
	m.threads[0].IsSpam = true
	m.spamView = true
	m.spamCount = 1
	m.selected = 0
	m.refreshPreview()

	m, cmd := press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(m.threads) != len(SeedThreads()) {
		t.Fatalf("lab first d should keep thread")
	}
	m, _ = press(t, m, "d")
	if len(m.threads) != len(SeedThreads())-1 || m.spamCount != 0 {
		t.Fatalf("lab delete threads=%d spamCount=%d", len(m.threads), m.spamCount)
	}

	backend := &fakeInboxBackend{threads: spamReviewThreads(), threadDeleteErr: errors.New("boom")}
	live := newLiveInbox(t, backend, liveAccount(true))
	live, cmd = press(t, live, ":", "s", "p", "a", "m", "-", "v", "i", "e", "w", "enter")
	live = settleCmd(t, live, cmd)
	live, cmd = press(t, live, "d", "d")
	live = settleCmd(t, live, cmd)
	if !live.toastErr || !strings.Contains(live.toast, "boom") {
		t.Fatalf("delete error toast = %q err=%v", live.toast, live.toastErr)
	}
}
