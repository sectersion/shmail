package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sectersion/shmail/internal/mail"
)

type scheduledLoadedMsg struct {
	items []ScheduledMessageInfo
	err   error
}

type scheduledCancelMsg struct {
	id  string
	err error
}

type scheduleResultMsg struct {
	req          SendRequest
	sendAt       time.Time
	outcome      SendOutcome
	err          error
	rescheduleID string
}

func (m Model) scheduleStore() (ScheduleStore, bool) {
	store, ok := m.inboxBackend.(ScheduleStore)
	return store, ok
}

func (m Model) loadScheduledCmd() tea.Cmd {
	store, ok := m.scheduleStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		items, err := store.Scheduled()
		return scheduledLoadedMsg{items: items, err: err}
	}
}

func (m Model) scheduleSendCmd(req SendRequest, sendAt time.Time) tea.Cmd {
	store, ok := m.scheduleStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		out, err := store.ScheduleSend(req, sendAt)
		return scheduleResultMsg{req: req, sendAt: sendAt, outcome: out, err: err}
	}
}

func (m Model) rescheduleCmd(id string, sendAt time.Time) tea.Cmd {
	store, ok := m.scheduleStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		err := store.Reschedule(id, sendAt)
		return scheduleResultMsg{sendAt: sendAt, err: err, rescheduleID: id}
	}
}

func (m Model) cancelScheduledCmd(id string) tea.Cmd {
	store, ok := m.scheduleStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return scheduledCancelMsg{id: id, err: store.CancelScheduled(id)}
	}
}

// openSchedulePrompt opens the UTC time prompt for a new compose send (forID
// empty) or to reschedule an existing scheduled message.
func (m Model) openSchedulePrompt(forID string, fromList bool) (tea.Model, tea.Cmd) {
	input := newInput(m.styles, "2027-01-02 14:00", 32)
	input.SetWidth(30)
	if forID != "" {
		for _, it := range m.scheduled {
			if it.ID == forID {
				input.SetValue(it.SendAt.UTC().Format("2006-01-02 15:04"))
				input.CursorEnd()
				break
			}
		}
	}
	m.scheduleInput = input
	m.scheduleErr = ""
	m.schedulePromptFor = forID
	m.scheduleFromList = fromList
	m.modal = modalSchedule
	return m, m.scheduleInput.Focus()
}

func (m Model) updateSchedulePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.scheduleErr = ""
		if m.scheduleFromList {
			m.modal = modalScheduled
			return m, nil
		}
		m.modal = modalCompose
		return m, m.focusComposeField()
	case "enter":
		return m.submitSchedulePrompt()
	}
	var cmd tea.Cmd
	m.scheduleInput, cmd = m.scheduleInput.Update(msg)
	m.scheduleErr = ""
	return m, cmd
}

func (m Model) submitSchedulePrompt() (tea.Model, tea.Cmd) {
	sendAt, err := mail.ParseScheduleTime(m.scheduleInput.Value(), time.Now())
	if err != nil {
		m.scheduleErr = err.Error()
		return m, nil
	}
	if m.schedulePromptFor != "" {
		return m, m.rescheduleCmd(m.schedulePromptFor, sendAt)
	}
	req, _, errText, focus := m.composeRequest()
	if errText != "" {
		m.modal = modalCompose
		m.compose.err = errText
		m.compose.focus = focus
		return m, m.focusComposeField()
	}
	return m, m.scheduleSendCmd(req, sendAt)
}

func (m Model) finishScheduledLoaded(msg scheduledLoadedMsg) (tea.Model, tea.Cmd) {
	m.scheduledLoaded = true
	if msg.err != nil {
		m.scheduledErr = msg.err.Error()
		return m, nil
	}
	m.scheduledErr = ""
	m.scheduled = msg.items
	if m.scheduledSel >= len(m.scheduled) {
		m.scheduledSel = len(m.scheduled) - 1
	}
	if m.scheduledSel < 0 {
		m.scheduledSel = 0
	}
	return m, nil
}

func (m Model) finishScheduledCancel(msg scheduledCancelMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.scheduledErr = msg.err.Error()
		return m, m.toastCmd()
	}
	m.scheduledErr = ""
	m.toastNow("Cancelled scheduled message", false)
	return m, tea.Batch(m.loadScheduledCmd(), m.toastCmd())
}

func (m Model) finishScheduleResult(msg scheduleResultMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.scheduleErr = msg.err.Error()
		m.modal = modalSchedule
		return m, nil
	}
	if msg.rescheduleID != "" {
		m.scheduleErr = ""
		m.modal = modalScheduled
		m.toastNow("Rescheduled for "+mail.FormatScheduleTime(msg.sendAt), false)
		return m, tea.Batch(m.loadScheduledCmd(), m.toastCmd())
	}
	draftID := m.compose.draftID
	m.modal = modalNone
	m.compose = composeState{}
	m.scheduleErr = ""
	m.schedulePromptFor = ""
	var delCmd tea.Cmd
	if draftID != "" && m.liveInbox() {
		delCmd = m.deleteDraftCmd(draftID)
	}
	to := msg.outcome.To
	if to == "" {
		to = msg.req.To
	}
	m.toastNow("Scheduled to "+to+" for "+mail.FormatScheduleTime(msg.sendAt), false)
	if msg.req.Mode == "new" || msg.req.Mode == "forward" {
		m.query = ""
		m.searchInput.SetValue("")
		m.selected = 0
		m.selectNewest = true
		m.previewFor = ""
		return m, tea.Batch(m.reloadThreadsCmd(""), delCmd, m.toastCmd())
	}
	return m, tea.Batch(m.reloadThreadsCmd(m.query), delCmd, m.toastCmd())
}

func (m Model) updateScheduledKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "?":
		m.modal = modalNone
		return m, nil
	case "j", "down":
		if m.scheduledSel < len(m.scheduled)-1 {
			m.scheduledSel++
		}
		return m, nil
	case "k", "up":
		if m.scheduledSel > 0 {
			m.scheduledSel--
		}
		return m, nil
	case "d":
		if len(m.scheduled) == 0 {
			return m, nil
		}
		it := m.scheduled[m.scheduledSel]
		if it.Attempts > 0 {
			m.scheduledErr = "that message is already sending and can't be cancelled"
			return m, nil
		}
		m.scheduledErr = ""
		return m, m.cancelScheduledCmd(it.ID)
	case "r":
		if len(m.scheduled) == 0 {
			return m, nil
		}
		it := m.scheduled[m.scheduledSel]
		if it.Attempts > 0 {
			m.scheduledErr = "that message is already sending and can't be rescheduled"
			return m, nil
		}
		return m.openSchedulePrompt(it.ID, true)
	case "R":
		return m, m.loadScheduledCmd()
	}
	return m, nil
}

func (m Model) schedulePromptModalView() string {
	st := m.styles
	w := 62
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	title := "Schedule send"
	if m.schedulePromptFor != "" {
		title = "Reschedule send"
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render(title))
	b.WriteString("\n\n")
	b.WriteString(st.Dim.Render("Send at (UTC, YYYY-MM-DD HH:MM)") + "\n")
	b.WriteString("  " + m.scheduleInput.View() + "\n")
	if m.scheduleErr != "" {
		b.WriteString("\n" + st.ErrorText.Render("! "+m.scheduleErr) + "\n")
	}
	b.WriteString("\n" + st.ModalHint.Render("enter schedule · esc back"))
	return st.ModalBox.Width(w).Render(b.String())
}

func (m Model) scheduledModalView() string {
	st := m.styles
	w := 76
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Scheduled sends"))
	b.WriteString("  " + st.Dim.Render("· UTC"))
	b.WriteString("\n\n")
	switch {
	case !m.scheduledLoaded && m.scheduledErr == "":
		b.WriteString(st.Dim.Render("loading…"))
	case len(m.scheduled) == 0:
		if m.scheduledErr != "" {
			b.WriteString(st.ErrorText.Render("! " + m.scheduledErr))
		} else {
			b.WriteString(st.Dim.Render("No scheduled messages."))
		}
	default:
		for i, it := range m.scheduled {
			marker := "  "
			style := st.Bold
			if i == m.scheduledSel {
				marker = "› "
				style = st.FuchsiaText
			}
			line := mail.FormatScheduleTime(it.SendAt) + "  to " + it.To
			if it.Attempts > 0 {
				line += "  (retrying)"
			}
			b.WriteString(marker + style.Render(line) + "\n")
			b.WriteString("    " + st.Dim.Render(it.Subject) + "\n")
		}
		if m.scheduledErr != "" {
			b.WriteString("\n" + st.ErrorText.Render("! "+m.scheduledErr) + "\n")
		}
	}
	b.WriteString("\n" + st.ModalHint.Render("j/k move · r reschedule · d cancel · R refresh · esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}
