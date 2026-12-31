package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

type composeState struct {
	mode     string // "new" or "reply"
	threadID string
	to       textinput.Model
	subject  textinput.Model
	body     textarea.Model
	focus    int // 0 to, 1 subject, 2 body
	err      string
	sending  bool

	// retryID and the draft snapshot remember a failed delivery so ctrl+d on
	// the unchanged draft retries the stored message instead of duplicating it.
	retryID      string
	retryTo      string
	retrySubject string
	retryBody    string
}

func (cs composeState) retryDraft(to, subject, body string) bool {
	return cs.retryID != "" && cs.retryTo == to && cs.retrySubject == subject && cs.retryBody == body
}

func (m *Model) composeBoxWidth() int {
	w := 80
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	return w
}

func (m *Model) composeInnerWidth() int {
	w := m.composeBoxWidth() - 6 // border + horizontal padding
	if w < 20 {
		w = 20
	}
	return w
}

func (m *Model) composeBodyHeight() int {
	h := m.height - 18
	if h > 10 {
		h = 10
	}
	if h < 4 {
		h = 4
	}
	return h
}

// openCompose opens the compose modal in "new" or "reply" mode.
func (m *Model) openCompose(mode string) tea.Cmd {
	st := m.styles
	inner := m.composeInnerWidth()

	to := newInput(st, "name@example.com", 120)
	subject := newInput(st, "subject", 120)
	body := textarea.New()
	body.Prompt = ""
	body.Placeholder = "write your message…"
	body.ShowLineNumbers = false
	body.CharLimit = 8000
	body.SetStyles(st.TextArea)
	body.SetWidth(inner)
	body.SetHeight(m.composeBodyHeight())

	cs := composeState{mode: mode, to: to, subject: subject, body: body}

	if mode == "reply" {
		if i := m.selectedThreadIdx(); i >= 0 {
			t := m.threads[i]
			cs.threadID = t.ID
			if t.IsSent() {
				cs.to.SetValue(t.To)
			} else {
				cs.to.SetValue(t.FromEmail)
			}
			subj := t.Subject
			if !strings.HasPrefix(strings.ToLower(subj), "re:") {
				subj = "Re: " + subj
			}
			cs.subject.SetValue(subj)
			if len(t.Messages) > 0 {
				last := t.Messages[len(t.Messages)-1]
				cs.body.SetValue(quoteLines(last, inner, 6))
			}
			cs.focus = 2
		}
	}

	m.compose = cs
	m.modal = modalCompose
	return m.focusComposeField()
}

func quoteLines(msg Message, width, maxLines int) string {
	body := strings.TrimRight(msg.Body, "\n")
	lines := strings.Split(body, "\n")
	if len(lines) > maxLines {
		lines = append([]string{"…"}, lines[len(lines)-maxLines:]...)
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteString("\n")
		}
		if strings.TrimSpace(l) == "" {
			b.WriteString(">")
			continue
		}
		b.WriteString("> " + l)
	}
	b.WriteString("\n\n")
	return b.String()
}

func (m *Model) focusComposeField() tea.Cmd {
	m.compose.to.Blur()
	m.compose.subject.Blur()
	m.compose.body.Blur()
	switch m.compose.focus {
	case 0:
		return m.compose.to.Focus()
	case 1:
		return m.compose.subject.Focus()
	default:
		return m.compose.body.Focus()
	}
}

func (m Model) updateComposeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	cs := &m.compose

	if cs.sending {
		return m, nil
	}

	switch k {
	case "esc":
		m.modal = modalNone
		m.compose = composeState{}
		return m, nil
	case "ctrl+d":
		return m.sendCompose()
	case "tab":
		cs.focus = (cs.focus + 1) % 3
		cs.err = ""
		return m, m.focusComposeField()
	case "shift+tab":
		cs.focus = (cs.focus + 2) % 3
		cs.err = ""
		return m, m.focusComposeField()
	}

	var cmd tea.Cmd
	switch cs.focus {
	case 0:
		cs.to, cmd = cs.to.Update(msg)
	case 1:
		cs.subject, cmd = cs.subject.Update(msg)
	default:
		cs.body, cmd = cs.body.Update(msg)
	}
	cs.err = ""
	return m, cmd
}

func (m Model) sendCompose() (tea.Model, tea.Cmd) {
	cs := &m.compose
	to := strings.TrimSpace(cs.to.Value())
	subject := strings.TrimSpace(cs.subject.Value())
	body := strings.TrimSpace(cs.body.Value())

	switch {
	case to == "":
		cs.err = "add a recipient"
		cs.focus = 0
		return m, m.focusComposeField()
	case !emailRe.MatchString(to):
		cs.err = "that doesn't look like an email address"
		cs.focus = 0
		return m, m.focusComposeField()
	case subject == "":
		cs.err = "add a subject"
		cs.focus = 1
		return m, m.focusComposeField()
	case body == "":
		cs.err = "write a message first"
		cs.focus = 2
		return m, m.focusComposeField()
	}

	cs.sending = true
	cs.err = ""
	m.busy = true
	m.busyWhat = "send"
	if m.liveInbox() {
		retryID := ""
		if cs.retryDraft(to, subject, body) {
			retryID = cs.retryID
		}
		req := SendRequest{Mode: cs.mode, ThreadID: cs.threadID, To: to, Subject: subject, Body: body}
		return m, tea.Batch(m.spinner.Tick, m.sendMailCmd(req, retryID))
	}
	done := tea.Tick(850*time.Millisecond, func(time.Time) tea.Msg {
		return sendDoneMsg{
			mode:     cs.mode,
			threadID: cs.threadID,
			to:       to,
			subject:  subject,
			body:     body,
		}
	})
	return m, tea.Batch(m.spinner.Tick, done)
}

func (m Model) finishSend(msg sendDoneMsg) Model {
	m.busy = false
	m.busyWhat = ""
	m.modal = modalNone
	m.compose = composeState{}

	date := time.Now().Format("Jan 2, 2006 · 15:04")
	newMsg := Message{
		FromName:  m.account.Username,
		FromEmail: m.account.Email,
		To:        msg.to,
		Date:      date,
		Body:      msg.body,
	}

	if msg.mode == "reply" {
		for i := range m.threads {
			if m.threads[i].ID == msg.threadID {
				m.threads[i].Messages = append(m.threads[i].Messages, newMsg)
				m.threads[i].Time = "now"
				m.threads[i].Unread = false
				m.previewFor = ""
				m.refreshPreview()
				m.viewport.GotoBottom()
				m.toastNow("Reply sent to "+msg.to+" · accepted by Resend", false)
				return m
			}
		}
	}

	th := Thread{
		ID:        fmt.Sprintf("local-%d", m.uid),
		FromName:  m.account.Username,
		FromEmail: m.account.Email,
		To:        msg.to,
		Subject:   msg.subject,
		Time:      "now",
		Messages:  []Message{newMsg},
	}
	m.uid++
	m.threads = append([]Thread{th}, m.threads...)
	m.query = ""
	m.searchInput.SetValue("")
	m.selected = 0
	m.focus = focusList
	m.previewFor = ""
	m.refreshPreview()
	m.toastNow("Sent to "+msg.to+" · accepted by Resend", false)
	return m
}

func (m Model) composeModalView() string {
	st := m.styles
	cs := m.compose
	inner := m.composeInnerWidth()

	title := "New message"
	if cs.mode == "reply" {
		title = "Reply"
	}

	label := func(i int, name string) string {
		if cs.focus == i && !cs.sending {
			return st.FieldLabelOn.Render(name)
		}
		return st.FieldLabel.Render(name)
	}

	toW := inner - 10
	if toW < 10 {
		toW = 10
	}
	cs.to.SetWidth(toW)
	cs.subject.SetWidth(toW)
	cs.body.SetWidth(toW)
	cs.body.SetHeight(m.composeBodyHeight())

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render(title))
	b.WriteString("\n\n")

	toLabel := label(0, "To")
	subjLabel := label(1, "Subject")
	b.WriteString("  " + toLabel + strings.Repeat(" ", max(1, 8-ansi.StringWidth("To"))) + cs.to.View() + "\n")
	b.WriteString("  " + subjLabel + strings.Repeat(" ", max(1, 8-ansi.StringWidth("Subject"))) + cs.subject.View() + "\n\n")

	b.WriteString("  " + label(2, "Message") + "\n")
	for _, bl := range strings.Split(cs.body.View(), "\n") {
		b.WriteString(strings.Repeat(" ", 10) + bl + "\n")
	}
	// remove the trailing newline added by the body loop; sections below
	// append their own.
	built := b.String()
	built = strings.TrimSuffix(built, "\n")
	b.Reset()
	b.WriteString(built)

	b.WriteString("\n")
	if cs.err != "" {
		b.WriteString(st.ErrorText.Render("  ! " + cs.err))
		b.WriteString("\n")
	}

	if cs.sending {
		b.WriteString(st.Spinner.Render("  " + m.spinner.View() + " sending via Resend…"))
		b.WriteString("\n")
	}
	hint := "tab next field · ctrl+d send · esc cancel"
	if cs.mode == "reply" {
		hint = "tab next field · ctrl+d send reply · esc cancel"
	}
	if !cs.sending && cs.retryDraft(strings.TrimSpace(cs.to.Value()), strings.TrimSpace(cs.subject.Value()), strings.TrimSpace(cs.body.Value())) {
		hint = "tab next field · ctrl+d retry · esc cancel"
	}
	b.WriteString("  " + st.ModalHint.Render(hint))

	box := st.ModalBox.Width(m.composeBoxWidth()).Render(b.String())
	return box
}
