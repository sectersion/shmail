package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sectersion/shmail/internal/mail"
)

func TestComposeSchedulePromptAndOutcome(t *testing.T) {
	raw := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Minute).Format("2006-01-02 15:04")
	sendAt, err := mail.ParseScheduleTime(raw, time.Now())
	if err != nil {
		t.Fatalf("ParseScheduleTime: %v", err)
	}
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSchedule = func(req SendRequest, at time.Time) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "5", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
			Subject: req.Subject, Time: "now",
			Messages: []Message{{
				ID: "m-sched", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
				Date: "Dec 31, 2026 · 18:00", Body: req.Body, Status: "queued", ScheduledAt: at,
			}},
		}}, backend.threads...)
		return SendOutcome{MessageID: "m-sched", ThreadID: "5", To: req.To}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab", "tab", "tab")
	m = typeText(t, m, "scheduled subject")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "scheduled body")
	m, _ = press(t, m, "ctrl+g")
	if m.modal != modalSchedule {
		t.Fatalf("ctrl+g modal = %v, want modalSchedule", m.modal)
	}
	m = typeText(t, m, "not a time")
	m, _ = press(t, m, "enter")
	if m.modal != modalSchedule || !strings.Contains(m.scheduleErr, "use YYYY-MM-DD HH:MM") {
		t.Fatalf("invalid schedule modal=%v err=%q", m.modal, m.scheduleErr)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalCompose || m.compose.subject.Value() != "scheduled subject" || m.compose.body.Value() != "scheduled body" {
		t.Fatalf("esc back to compose modal=%v subject=%q body=%q", m.modal, m.compose.subject.Value(), m.compose.body.Value())
	}
	if len(backend.scheduleCalls) != 0 {
		t.Fatalf("invalid schedule called backend: %+v", backend.scheduleCalls)
	}

	m, _ = press(t, m, "ctrl+g")
	m = typeText(t, m, raw)
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.scheduleCalls) != 1 {
		t.Fatalf("schedule calls = %d, want 1", len(backend.scheduleCalls))
	}
	call := backend.scheduleCalls[0]
	if call.Mode != "new" || call.To != "friend@example.com" || call.Subject != "scheduled subject" || call.Body != "scheduled body" {
		t.Fatalf("schedule req = %+v", call)
	}
	if !backend.scheduleTimes[0].Equal(sendAt) {
		t.Fatalf("schedule time = %v, want %v", backend.scheduleTimes[0], sendAt)
	}
	if m.modal != modalNone || m.busy || m.busyWhat != "" {
		t.Fatalf("after schedule modal=%v busy=%v what=%q", m.modal, m.busy, m.busyWhat)
	}
	wantToast := "Scheduled to friend@example.com for " + mail.FormatScheduleTime(sendAt)
	if m.toastErr || !strings.Contains(m.toast, wantToast) {
		t.Fatalf("toast = %q err=%v, want %q", m.toast, m.toastErr, wantToast)
	}
	if len(m.threads) != 3 || m.threads[0].Messages[0].Status != "queued" || !m.threads[0].Messages[0].ScheduledAt.Equal(sendAt) {
		t.Fatalf("threads after schedule = %+v", m.threads)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "scheduled for "+mail.FormatScheduleTime(sendAt)) {
		t.Fatalf("%s", "preview missing scheduled status:"+string(rune(10))+view)
	}
}

func TestComposeScheduleValidatesBeforePromptSubmit(t *testing.T) {
	raw := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Minute).Format("2006-01-02 15:04")
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c", "ctrl+g")
	m = typeText(t, m, raw)
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose || m.compose.err != "add a recipient" {
		t.Fatalf("empty compose schedule modal=%v err=%q", m.modal, m.compose.err)
	}
	if len(backend.scheduleCalls) != 0 {
		t.Fatalf("invalid compose reached backend: %+v", backend.scheduleCalls)
	}
}

func TestScheduledModalListCancelReschedule(t *testing.T) {
	at1 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Minute)
	at2 := at1.Add(24 * time.Hour)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		scheduled: []ScheduledMessageInfo{
			{ID: "1", ThreadID: "1", To: "maya@chen.dev", Subject: "first scheduled", SendAt: at1},
			{ID: "2", ThreadID: "2", To: "arjun@patel.codes", Subject: "second scheduled", SendAt: at2},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "s", "c", "h", "e", "d", "u", "l", "e", "d", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalScheduled || !m.scheduledLoaded || len(m.scheduled) != 2 {
		t.Fatalf("scheduled modal=%v loaded=%v items=%+v", m.modal, m.scheduledLoaded, m.scheduled)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Scheduled sends", mail.FormatScheduleTime(at1), "maya@chen.dev", "first scheduled", "arjun@patel.codes", "second scheduled"} {
		if !strings.Contains(view, want) {
			t.Fatalf("%s", "scheduled view missing "+want+":"+string(rune(10))+view)
		}
	}

	// Cancel the selected (first) scheduled message.
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.cancelScheduledCalls) != 1 || backend.cancelScheduledCalls[0] != "1" {
		t.Fatalf("cancel calls = %v", backend.cancelScheduledCalls)
	}
	if len(m.scheduled) != 1 || m.scheduled[0].ID != "2" || m.toastErr || !strings.Contains(m.toast, "Cancelled scheduled message") {
		t.Fatalf("after cancel scheduled=%+v toast=%q err=%v", m.scheduled, m.toast, m.toastErr)
	}

	// Reschedule the remaining message.
	m, _ = press(t, m, "r")
	if m.modal != modalSchedule || m.schedulePromptFor != "2" {
		t.Fatalf("reschedule prompt modal=%v for=%q", m.modal, m.schedulePromptFor)
	}
	if got := m.scheduleInput.Value(); got != at2.UTC().Format("2006-01-02 15:04") {
		t.Fatalf("reschedule prefill = %q", got)
	}
	newAt := at2.Add(3 * time.Hour).Truncate(time.Minute)
	m.scheduleInput.SetValue(newAt.UTC().Format("2006-01-02 15:04"))
	m.scheduleInput.CursorEnd()
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.rescheduleCalls) != 1 || backend.rescheduleCalls[0] != "2" || !backend.rescheduleTimes[0].Equal(newAt) {
		t.Fatalf("reschedule calls = %v times = %v", backend.rescheduleCalls, backend.rescheduleTimes)
	}
	if m.modal != modalScheduled || m.toastErr || !strings.Contains(m.toast, "Rescheduled for "+mail.FormatScheduleTime(newAt)) {
		t.Fatalf("after reschedule modal=%v toast=%q err=%v", m.modal, m.toast, m.toastErr)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, mail.FormatScheduleTime(newAt)) {
		t.Fatalf("%s", "rescheduled view missing new time:"+string(rune(10))+view)
	}

	// A message already being retried cannot be cancelled or rescheduled.
	m.scheduled = []ScheduledMessageInfo{{ID: "3", To: "x@example.com", Subject: "retrying", SendAt: newAt, Attempts: 1}}
	m.scheduledSel = 0
	m, _ = press(t, m, "d")
	if !strings.Contains(m.scheduledErr, "already sending") || len(backend.cancelScheduledCalls) != 1 {
		t.Fatalf("locked cancel err=%q calls=%v", m.scheduledErr, backend.cancelScheduledCalls)
	}
	m, _ = press(t, m, "r")
	if m.modal != modalScheduled || !strings.Contains(m.scheduledErr, "already sending") {
		t.Fatalf("locked reschedule modal=%v err=%q", m.modal, m.scheduledErr)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatalf("esc modal = %v, want none", m.modal)
	}
}

func TestScheduledModalErrorsAndPromptBack(t *testing.T) {
	at := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Minute)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		scheduled: []ScheduledMessageInfo{
			{ID: "1", To: "maya@chen.dev", Subject: "first", SendAt: at},
		},
	}
	backend.onCancelScheduled = func(id string) error {
		return errors.New("couldn't cancel that scheduled message — try again")
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "s", "c", "h", "e", "d", "u", "l", "e", "d", "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if m.modal != modalScheduled || !strings.Contains(m.scheduledErr, "couldn't cancel") {
		t.Fatalf("cancel error modal=%v err=%q", m.modal, m.scheduledErr)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "couldn't cancel") {
		t.Fatalf("%s", "cancel error missing from view:"+string(rune(10))+view)
	}

	// A reschedule error keeps the prompt open with the reason; esc goes back
	// to the scheduled list.
	backend.onReschedule = func(id string, sendAt time.Time) error {
		return errors.New("that minute is full — pick another time")
	}
	m, _ = press(t, m, "r")
	if m.modal != modalSchedule {
		t.Fatalf("reschedule prompt modal=%v", m.modal)
	}
	m.scheduleInput.SetValue(at.Add(3 * time.Hour).UTC().Format("2006-01-02 15:04"))
	m.scheduleInput.CursorEnd()
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSchedule || !strings.Contains(m.scheduleErr, "that minute is full") {
		t.Fatalf("reschedule error modal=%v err=%q", m.modal, m.scheduleErr)
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalScheduled {
		t.Fatalf("esc from reschedule modal=%v, want modalScheduled", m.modal)
	}

	// A load error is shown in the list modal.
	backend.scheduledErr = errors.New("couldn't load scheduled messages — try again")
	m, _ = press(t, m, "esc")
	m, cmd = press(t, m, ":", "s", "c", "h", "e", "d", "u", "l", "e", "d", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalScheduled || !strings.Contains(m.scheduledErr, "couldn't load") {
		t.Fatalf("load error modal=%v err=%q", m.modal, m.scheduledErr)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "couldn't load scheduled messages") {
		t.Fatalf("%s", "load error missing from view:"+string(rune(10))+view)
	}
}
