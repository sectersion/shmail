package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sectersion/shmail/internal/mail"
)

const (
	composeFocusTo = iota
	composeFocusCC
	composeFocusBCC
	composeFocusSubject
	composeFocusBody
)

var errBadAddress = errors.New("that doesn't look like an email address")

type composeState struct {
	mode        string // "new", "reply", "reply-all", or "forward"
	threadID    string
	draftID     string
	to          textinput.Model
	cc          textinput.Model
	bcc         textinput.Model
	subject     textinput.Model
	body        textarea.Model
	focus       int // 0 to, 1 cc, 2 bcc, 3 subject, 4 body
	err         string
	sending     bool
	suggestions []Contact
	suggestIdx  int

	// retryID and the draft snapshot remember a failed delivery so ctrl+d on
	// the unchanged draft retries the stored message instead of duplicating it.
	retryID      string
	retryTo      string
	retryCC      string
	retryBCC     string
	retrySubject string
	retryBody    string
}

func (cs composeState) retryDraft(to, cc, bcc, subject, body string) bool {
	return cs.retryID != "" && cs.retryTo == to && cs.retryCC == cc && cs.retryBCC == bcc &&
		cs.retrySubject == subject && cs.retryBody == body
}

func parseRecipientList(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	addrs, err := mail.SplitAddressList(raw)
	if err != nil {
		return nil, errBadAddress
	}
	out := make([]string, 0, len(addrs))
	seen := make(map[string]bool, len(addrs))
	for _, a := range addrs {
		addr := mail.NormalizeAddress(a.Addr)
		if err := mail.ValidateAddress(addr); err != nil {
			return nil, errBadAddress
		}
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	if len(out) == 0 {
		return nil, errBadAddress
	}
	return out, nil
}

func composeDraftValues(cs composeState) (to, cc, bcc, subject, body string) {
	norm := func(raw string) string {
		addrs, err := parseRecipientList(raw)
		if err != nil {
			return strings.TrimSpace(raw)
		}
		return strings.Join(addrs, ", ")
	}
	return norm(cs.to.Value()), norm(cs.cc.Value()), norm(cs.bcc.Value()),
		strings.TrimSpace(cs.subject.Value()), strings.TrimSpace(cs.body.Value())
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
	h := m.height - 21
	if h > 9 {
		h = 9
	}
	if h < 3 {
		h = 3
	}
	return h
}

func (m *Model) newComposeState(mode string) composeState {
	st := m.styles
	inner := m.composeInnerWidth()
	to := newInput(st, "name@example.com", 240)
	cc := newInput(st, "cc (optional)", 240)
	bcc := newInput(st, "bcc (optional)", 240)
	subject := newInput(st, "subject", 160)
	body := textarea.New()
	body.Prompt = ""
	body.Placeholder = "write your message…"
	body.ShowLineNumbers = false
	body.CharLimit = 8000
	body.SetStyles(st.TextArea)
	body.SetWidth(inner)
	body.SetHeight(m.composeBodyHeight())
	return composeState{mode: mode, to: to, cc: cc, bcc: bcc, subject: subject, body: body}
}

func composeHasContent(cs composeState) bool {
	for _, v := range []string{cs.to.Value(), cs.cc.Value(), cs.bcc.Value(), cs.subject.Value(), cs.body.Value()} {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

func composeDraftInfo(cs composeState) DraftInfo {
	return DraftInfo{
		ID:       cs.draftID,
		Mode:     cs.mode,
		ThreadID: cs.threadID,
		To:       cs.to.Value(),
		CC:       cs.cc.Value(),
		BCC:      cs.bcc.Value(),
		Subject:  cs.subject.Value(),
		Body:     cs.body.Value(),
	}
}

// openComposeDraft resumes a saved draft in the compose modal.
func (m *Model) openComposeDraft(d DraftInfo) tea.Cmd {
	cs := m.newComposeState(d.Mode)
	if cs.mode == "" {
		cs.mode = "new"
	}
	cs.threadID = d.ThreadID
	cs.draftID = d.ID
	cs.to.SetValue(d.To)
	cs.cc.SetValue(d.CC)
	cs.bcc.SetValue(d.BCC)
	cs.subject.SetValue(d.Subject)
	cs.body.SetValue(d.Body)
	if strings.TrimSpace(d.Body) == "" {
		cs.focus = composeFocusSubject
	} else {
		cs.focus = composeFocusBody
	}
	m.contacts = contactsFromThreads(m.threads, m.account.Email)
	m.compose = cs
	m.modal = modalCompose
	return m.focusComposeField()
}

// openCompose opens the compose modal in "new", "reply", "reply-all", or
// "forward" mode.
func (m *Model) openCompose(mode string) tea.Cmd {
	inner := m.composeInnerWidth()
	cs := m.newComposeState(mode)

	if mode == "reply" || mode == "reply-all" || mode == "forward" {
		if i := m.selectedThreadIdx(); i >= 0 {
			t := m.threads[i]
			if mode == "reply" || mode == "reply-all" {
				cs.threadID = t.ID
			}
			if len(t.Messages) > 0 {
				last := t.Messages[len(t.Messages)-1]
				self := strings.ToLower(m.account.Email)
				outgoing := strings.EqualFold(last.FromEmail, m.account.Email)
				switch mode {
				case "reply":
					if outgoing {
						cs.to.SetValue(last.To)
					} else {
						cs.to.SetValue(last.FromEmail)
					}
					cs.subject.SetValue(replySubject(t.Subject))
					cs.body.SetValue(quoteLines(last, inner, 6))
					cs.focus = composeFocusBody
				case "reply-all":
					to := last.FromEmail
					if outgoing {
						to = last.To
					}
					cs.to.SetValue(to)
					cc := replyAllCC(last, outgoing, self, to)
					cs.cc.SetValue(strings.Join(cc, ", "))
					cs.subject.SetValue(replySubject(t.Subject))
					cs.body.SetValue(quoteLines(last, inner, 6))
					cs.focus = composeFocusBody
				case "forward":
					cs.subject.SetValue(forwardSubject(t.Subject))
					cs.body.SetValue(forwardText(t.Subject, last))
					cs.focus = composeFocusTo
				}
			} else if mode != "forward" {
				cs.subject.SetValue(replySubject(t.Subject))
			}
		}
	}

	m.contacts = contactsFromThreads(m.threads, m.account.Email)
	m.compose = cs
	m.modal = modalCompose
	return m.focusComposeField()
}

func replySubject(subject string) string {
	s := strings.TrimSpace(subject)
	if strings.HasPrefix(strings.ToLower(s), "re:") {
		return s
	}
	return "Re: " + s
}

func forwardSubject(subject string) string {
	s := strings.TrimSpace(subject)
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "fwd:") || strings.HasPrefix(low, "fw:") {
		return s
	}
	return "Fwd: " + s
}

func addressField(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	addrs, err := mail.SplitAddressList(raw)
	if err != nil {
		return strings.Split(raw, ",")
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, mail.NormalizeAddress(a.Addr))
	}
	return out
}

func replyAllCC(last Message, outgoing bool, self, to string) []string {
	var candidates []string
	if outgoing {
		candidates = append(candidates, addressField(last.CC)...)
	} else {
		candidates = append(candidates, addressField(last.To)...)
		candidates = append(candidates, addressField(last.CC)...)
	}
	drop := map[string]bool{strings.ToLower(strings.TrimSpace(self)): true}
	for _, addr := range addressField(to) {
		drop[strings.ToLower(addr)] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, addr := range candidates {
		addr = strings.TrimSpace(addr)
		key := strings.ToLower(addr)
		if addr == "" || drop[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, addr)
	}
	return out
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

func forwardText(subject string, msg Message) string {
	var b strings.Builder
	b.WriteString("---------- Forwarded message ---------\n")
	b.WriteString("From: " + mail.FormatAddress(msg.FromName, msg.FromEmail) + "\n")
	if msg.To != "" {
		b.WriteString("To: " + msg.To + "\n")
	}
	if msg.CC != "" {
		b.WriteString("Cc: " + msg.CC + "\n")
	}
	b.WriteString("Date: " + msg.Date + "\n")
	b.WriteString("Subject: " + subject + "\n\n")
	body := strings.TrimRight(msg.Body, "\n")
	lines := strings.Split(body, "\n")
	if len(lines) > 30 {
		lines = append([]string{"…"}, lines[len(lines)-30:]...)
	}
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\n\n")
	return b.String()
}

func (m *Model) focusComposeField() tea.Cmd {
	m.compose.to.Blur()
	m.compose.cc.Blur()
	m.compose.bcc.Blur()
	m.compose.subject.Blur()
	m.compose.body.Blur()
	var cmd tea.Cmd
	switch m.compose.focus {
	case composeFocusTo:
		cmd = m.compose.to.Focus()
	case composeFocusCC:
		cmd = m.compose.cc.Focus()
	case composeFocusBCC:
		cmd = m.compose.bcc.Focus()
	case composeFocusSubject:
		cmd = m.compose.subject.Focus()
	default:
		cmd = m.compose.body.Focus()
	}
	m.refreshComposeSuggestions()
	return cmd
}

func splitRecipientToken(value string) (prefix, token string) {
	if idx := strings.LastIndex(value, ","); idx >= 0 {
		return value[:idx+1], value[idx+1:]
	}
	return "", value
}

func (m *Model) refreshComposeSuggestions() {
	cs := &m.compose
	cs.suggestions = nil
	cs.suggestIdx = 0
	if cs.focus > composeFocusBCC {
		return
	}
	var value string
	switch cs.focus {
	case composeFocusTo:
		value = cs.to.Value()
	case composeFocusCC:
		value = cs.cc.Value()
	case composeFocusBCC:
		value = cs.bcc.Value()
	}
	prefix, rawToken := splitRecipientToken(value)
	token := strings.ToLower(strings.TrimSpace(rawToken))
	if token == "" {
		return
	}
	existing := map[string]bool{}
	for _, part := range strings.Split(prefix, ",") {
		if a := strings.ToLower(strings.TrimSpace(part)); a != "" {
			existing[a] = true
		}
	}
	for _, c := range m.contacts {
		addr := strings.ToLower(c.Addr)
		if addr == "" || addr == token || existing[addr] {
			continue
		}
		if strings.Contains(addr, token) || strings.Contains(strings.ToLower(c.Name), token) {
			cs.suggestions = append(cs.suggestions, c)
			if len(cs.suggestions) >= 5 {
				break
			}
		}
	}
}

func (m *Model) cycleComposeSuggestion(delta int) bool {
	cs := &m.compose
	n := len(cs.suggestions)
	if n == 0 {
		return false
	}
	cs.suggestIdx = (cs.suggestIdx + delta + n) % n
	return true
}

func (m *Model) insertComposeSuggestion() bool {
	cs := &m.compose
	if len(cs.suggestions) == 0 {
		return false
	}
	idx := cs.suggestIdx
	if idx < 0 || idx >= len(cs.suggestions) {
		idx = 0
	}
	sug := cs.suggestions[idx]
	var field *textinput.Model
	switch cs.focus {
	case composeFocusTo:
		field = &cs.to
	case composeFocusCC:
		field = &cs.cc
	case composeFocusBCC:
		field = &cs.bcc
	default:
		return false
	}
	prefix, _ := splitRecipientToken(field.Value())
	prefix = strings.TrimSpace(prefix)
	if prefix != "" {
		prefix += " "
	}
	field.SetValue(prefix + sug.Addr)
	field.CursorEnd()
	cs.suggestions = nil
	cs.suggestIdx = 0
	cs.err = ""
	return true
}

func (m Model) updateComposeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	cs := &m.compose

	if cs.sending {
		return m, nil
	}

	if cs.focus <= composeFocusBCC && len(cs.suggestions) > 0 {
		switch k {
		case "up":
			m.cycleComposeSuggestion(-1)
			return m, nil
		case "down":
			m.cycleComposeSuggestion(1)
			return m, nil
		case "tab":
			if m.insertComposeSuggestion() {
				if m.liveInbox() && composeHasContent(*cs) {
					m.draftSeq++
					return m, draftTickCmd(m.draftSeq)
				}
				return m, nil
			}
		}
	}

	switch k {
	case "esc":
		var save tea.Cmd
		if m.liveInbox() && composeHasContent(*cs) {
			save = m.saveDraftCmd(true)
		}
		m.modal = modalNone
		m.compose = composeState{}
		return m, save
	case "ctrl+s":
		if m.liveInbox() && composeHasContent(*cs) {
			return m, m.saveDraftCmd(false)
		}
		return m, nil
	case "ctrl+t":
		m.modal = modalTemplates
		m.templateReturnCompose = true
		m.templateSel = 0
		m.templatesErr = ""
		m.templatesLoaded = false
		if m.liveInbox() {
			if cmd := m.loadTemplatesCmd(); cmd != nil {
				return m, cmd
			}
		}
		m.templatesLoaded = true
		m.templates = nil
		return m, nil
	case "ctrl+g":
		if !m.liveInbox() {
			cs.err = "scheduling needs a live session"
			return m, nil
		}
		if _, ok := m.scheduleStore(); !ok {
			cs.err = "scheduling isn't available here"
			return m, nil
		}
		return m.openSchedulePrompt("", false)
	case "ctrl+d":
		return m.sendCompose()
	case "tab":
		cs.focus = (cs.focus + 1) % 5
		cs.err = ""
		return m, m.focusComposeField()
	case "shift+tab":
		cs.focus = (cs.focus + 4) % 5
		cs.err = ""
		return m, m.focusComposeField()
	}

	var cmd tea.Cmd
	switch cs.focus {
	case composeFocusTo:
		cs.to, cmd = cs.to.Update(msg)
	case composeFocusCC:
		cs.cc, cmd = cs.cc.Update(msg)
	case composeFocusBCC:
		cs.bcc, cmd = cs.bcc.Update(msg)
	case composeFocusSubject:
		cs.subject, cmd = cs.subject.Update(msg)
	default:
		cs.body, cmd = cs.body.Update(msg)
	}
	cs.err = ""
	m.refreshComposeSuggestions()
	if m.liveInbox() && composeHasContent(*cs) {
		m.draftSeq++
		return m, tea.Batch(cmd, draftTickCmd(m.draftSeq))
	}
	return m, cmd
}

// composeRequest validates the compose fields and builds the send request.
// On validation failure it returns an error message and the field to focus.
func (m Model) composeRequest() (SendRequest, string, string, int) {
	cs := &m.compose
	toRaw := strings.TrimSpace(cs.to.Value())
	ccRaw := strings.TrimSpace(cs.cc.Value())
	bccRaw := strings.TrimSpace(cs.bcc.Value())
	subject := strings.TrimSpace(cs.subject.Value())
	body := strings.TrimSpace(cs.body.Value())

	toAddrs, err := parseRecipientList(toRaw)
	switch {
	case err != nil:
		return SendRequest{}, "", err.Error(), composeFocusTo
	case len(toAddrs) == 0:
		return SendRequest{}, "", "add a recipient", composeFocusTo
	}
	ccAddrs, err := parseRecipientList(ccRaw)
	if err != nil {
		return SendRequest{}, "", "Cc: " + err.Error(), composeFocusCC
	}
	bccAddrs, err := parseRecipientList(bccRaw)
	if err != nil {
		return SendRequest{}, "", "Bcc: " + err.Error(), composeFocusBCC
	}
	switch {
	case subject == "":
		return SendRequest{}, "", "add a subject", composeFocusSubject
	case body == "":
		return SendRequest{}, "", "write a message first", composeFocusBody
	}
	to := strings.Join(toAddrs, ", ")
	cc := strings.Join(ccAddrs, ", ")
	bcc := strings.Join(bccAddrs, ", ")
	return SendRequest{Mode: cs.mode, ThreadID: cs.threadID, To: to, CC: cc, BCC: bcc, Subject: subject, Body: body}, to, "", -1
}

func (m Model) sendCompose() (tea.Model, tea.Cmd) {
	cs := &m.compose
	req, _, errText, focus := m.composeRequest()
	if errText != "" {
		cs.err = errText
		cs.focus = focus
		return m, m.focusComposeField()
	}
	cs.sending = true
	cs.err = ""
	m.busy = true
	m.busyWhat = "send"
	if m.liveInbox() {
		retryID := ""
		if cs.retryDraft(req.To, req.CC, req.BCC, req.Subject, req.Body) {
			retryID = cs.retryID
		}
		return m, tea.Batch(m.spinner.Tick, m.sendMailCmd(req, retryID))
	}
	done := tea.Tick(850*time.Millisecond, func(time.Time) tea.Msg {
		return sendDoneMsg{
			mode:     req.Mode,
			threadID: req.ThreadID,
			to:       req.To,
			cc:       req.CC,
			bcc:      req.BCC,
			subject:  req.Subject,
			body:     req.Body,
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
		CC:        msg.cc,
		BCC:       msg.bcc,
		Date:      date,
		Body:      msg.body,
	}

	if msg.mode == "reply" || msg.mode == "reply-all" {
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
	switch cs.mode {
	case "reply":
		title = "Reply"
	case "reply-all":
		title = "Reply all"
	case "forward":
		title = "Forward"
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
	cs.cc.SetWidth(toW)
	cs.bcc.SetWidth(toW)
	cs.subject.SetWidth(toW)
	cs.body.SetWidth(toW)
	cs.body.SetHeight(m.composeBodyHeight())

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render(title))
	b.WriteString("\n\n")

	field := func(i int, labelText, value string) {
		lab := label(i, labelText)
		pad := max(1, 8-ansi.StringWidth(labelText))
		b.WriteString("  " + lab + strings.Repeat(" ", pad) + value + "\n")
	}
	field(composeFocusTo, "To", cs.to.View())
	field(composeFocusCC, "Cc", cs.cc.View())
	field(composeFocusBCC, "Bcc", cs.bcc.View())
	if cs.focus <= composeFocusBCC && len(cs.suggestions) > 0 {
		for i, sug := range cs.suggestions {
			marker := "  "
			style := st.Dim
			if i == cs.suggestIdx {
				marker = "› "
				style = st.FuchsiaText
			}
			label := sug.Addr
			if sug.Name != "" {
				label += " (" + sug.Name + ")"
			}
			b.WriteString("    " + marker + style.Render(label) + "\n")
		}
	}
	field(composeFocusSubject, "Subject", cs.subject.View())
	b.WriteString("\n")

	b.WriteString("  " + label(composeFocusBody, "Message") + "\n")
	for _, bl := range strings.Split(cs.body.View(), "\n") {
		b.WriteString(strings.Repeat(" ", 10) + bl + "\n")
	}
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
	hint := "tab next field · ctrl+d send · ctrl+g schedule · esc cancel"
	switch cs.mode {
	case "reply":
		hint = "tab next field · ctrl+d send reply · ctrl+g schedule · esc cancel"
	case "reply-all":
		hint = "tab next field · ctrl+d send reply all · ctrl+g schedule · esc cancel"
	case "forward":
		hint = "tab next field · ctrl+d send forward · ctrl+g schedule · esc cancel"
	}
	to, cc, bcc, subject, body := composeDraftValues(cs)
	if !cs.sending && cs.retryDraft(to, cc, bcc, subject, body) {
		hint = "tab next field · ctrl+d retry · esc cancel"
	} else if cs.draftID != "" && m.liveInbox() {
		hint += " · draft saved"
	}
	b.WriteString("  " + st.ModalHint.Render(hint))

	box := st.ModalBox.Width(m.composeBoxWidth()).Render(b.String())
	return box
}
