package tui

import (
	"crypto/rand"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sectersion/shmail/internal/mail"
)

type toastExpiredMsg struct{ seq int }

type refreshDoneMsg struct{}

type sendDoneMsg struct {
	mode     string
	threadID string
	to       string
	cc       string
	bcc      string
	subject  string
	body     string
}

// ---------- help ----------

func (m Model) helpModalView() string {
	st := m.styles
	w := 60
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Keyboard shortcuts"))
	b.WriteString("\n\n")
	b.WriteString(m.helpColumnsView(inner))
	b.WriteString("\n")
	b.WriteString(st.ModalHint.Render("esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}

// helpColumnsView lays the help groups out as columns, falling back to a
// vertical stack when the modal is too narrow.
func (m Model) helpColumnsView(inner int) string {
	st := m.styles
	type row struct{ k, d string }
	var cols []string
	var widths []int
	for _, g := range m.keys.FullHelp() {
		keyW := 0
		var rows []row
		for _, bnd := range g {
			h := bnd.Help()
			if h.Key == "" && h.Desc == "" {
				continue
			}
			if ansi.StringWidth(h.Key) > keyW {
				keyW = ansi.StringWidth(h.Key)
			}
			rows = append(rows, row{h.Key, h.Desc})
		}
		lines := make([]string, 0, len(rows))
		for _, r := range rows {
			k := st.Help.FullKey.Render(padRight(r.k, keyW))
			lines = append(lines, k+"  "+st.Help.FullDesc.Render(r.d))
		}
		col := strings.Join(lines, "\n")
		cols = append(cols, col)
		widths = append(widths, lipgloss.Width(col))
	}
	const gap = 2
	total := 0
	for i, w := range widths {
		total += w
		if i > 0 {
			total += gap
		}
	}
	if total > inner {
		return strings.Join(cols, "\n")
	}
	out := cols[0]
	for i := 1; i < len(cols); i++ {
		out = lipgloss.JoinHorizontal(lipgloss.Top, out, strings.Repeat(" ", gap), cols[i])
	}
	return out
}

// ---------- keys ----------

func (m Model) keysModalView() string {
	st := m.styles
	w := 66
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("SSH keys"))
	b.WriteString("  " + st.Dim.Render("· "+m.account.Email))
	b.WriteString("\n\n")

	keyLine := func(n int, label, typ, fp, note string) {
		b.WriteString(st.FuchsiaText.Render(fmt.Sprintf("%d", n)) + "  " + st.Bold.Render(label) + " " + st.Dim.Render(typ) + "\n")
		b.WriteString("   " + st.Dim.Render(fp) + "\n")
		b.WriteString("   " + st.Faint.Render(note) + "\n")
	}
	loc := m.location()
	renderKey := func(i int, k SSHKeyInfo) {
		label := k.Label
		if label == "" {
			label = fmt.Sprintf("key %d", i+1)
		}
		note := "added " + k.Added.In(loc).Format("Jan 2, 2006")
		if k.Current {
			note += " · this session"
		}
		if !k.LastUsed.IsZero() {
			note += " · last used " + k.LastUsed.In(loc).Format("Jan 2, 2006")
		}
		keyLine(i+1, label, k.Type, k.Fingerprint, note)
	}
	if m.liveInbox() {
		switch {
		case !m.keysLoaded && m.keysErr == "":
			b.WriteString(st.Dim.Render("loading keys…"))
		case m.keysErr != "":
			b.WriteString(st.ErrorText.Render("! " + m.keysErr))
		case len(m.sshKeys) == 0:
			b.WriteString(st.Dim.Render("No keys on this account yet."))
		default:
			for i, k := range m.sshKeys {
				renderKey(i, k)
			}
		}
	} else if len(m.sshKeys) > 0 {
		for i, k := range m.sshKeys {
			renderKey(i, k)
		}
	} else {
		keyLine(1, KeyLabel, KeyType, KeyFP, "added Dec 24, 2026 · this session")
		keyLine(2, "yubikey-5c", "ed25519", "SHA256:Qw3r…7LmZ", "added Dec 29, 2026 · backup key")
	}

	b.WriteString("\n")
	if m.recoveryCount > 0 {
		b.WriteString(st.GreenText.Render(fmt.Sprintf("✓ %d unused recovery code%s", m.recoveryCount, plural(m.recoveryCount))) +
			" " + st.Dim.Render("· each works once at recover@") + "\n")
		b.WriteString(st.Dim.Render("Run :recovery to replace them with a fresh set.") + "\n\n")
	} else {
		note := st.WarnBox.Width(inner).Render(st.WarnText.Render("No recovery codes yet.") + " " +
			st.Dim.Render("Add a backup key with :keys add, or generate one-time codes with :recovery."))
		b.WriteString(note + "\n\n")
	}
	b.WriteString(st.ModalHint.Render(":keys add · :keys remove <n> · esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- invite ----------

const inviteAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomCode() string {
	pick := func(n int) string {
		buf := make([]byte, n)
		if _, err := rand.Read(buf); err != nil {
			return strings.Repeat("X", n)
		}
		out := make([]byte, n)
		for i, v := range buf {
			out[i] = inviteAlphabet[int(v)%len(inviteAlphabet)]
		}
		return string(out)
	}
	return "SH-" + pick(4) + "-" + pick(4)
}

func (m *Model) mintCode() {
	m.inviteCode = randomCode()
	m.inviteExpires = time.Now().Add(mail.InviteTTL)
}

func (m Model) inviteModalView() string {
	st := m.styles
	w := 60
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	code := m.inviteCode
	if code == "" {
		code = "SH-XXXX-XXXX"
	}
	codeStyle := lipgloss.NewStyle().Foreground(st.Fuchsia).Bold(true)

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Invite code"))
	b.WriteString("  " + st.Faint.Render("owner only") + "\n\n")
	expiry := "single use · expires in 15 minutes"
	if !m.inviteExpires.IsZero() {
		at := m.inviteExpires.In(m.location()).Format("3:04 PM")
		if remaining := time.Until(m.inviteExpires); remaining <= 0 {
			expiry = "expired — :invite for a new code"
		} else {
			total := int(remaining.Round(time.Second).Seconds())
			if total < 0 {
				total = 0
			}
			expiry = fmt.Sprintf("single use · expires at %s · in %d:%02d", at, total/60, total%60)
		}
	}
	b.WriteString(centerIn(codeStyle.Render(code), inner) + "\n\n")
	b.WriteString(centerIn(st.Dim.Render(expiry), inner) + "\n\n")

	cmd := "ssh register@" + m.mailDomain() + " -p " + m.sshPort()
	b.WriteString(st.FieldLabel.Render("share with one person, they run:"))
	b.WriteString("\n")
	b.WriteString("  " + st.IndigoText.Render(ansi.Truncate(cmd, inner-2, "…")))
	b.WriteString("\n\n")
	b.WriteString(st.ModalHint.Render("esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- command palette ----------

func (m *Model) openCommand() {
	m.modal = modalCommand
	m.cmdError = ""
	m.cmdSel = 0
	m.cmdInput.SetValue("")
	m.cmdHistIdx = len(m.cmdHistory)
}

func (m *Model) rememberCmd(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if len(m.cmdHistory) == 0 || m.cmdHistory[len(m.cmdHistory)-1] != raw {
		m.cmdHistory = append(m.cmdHistory, raw)
	}
	m.cmdHistIdx = len(m.cmdHistory)
}

func (m *Model) cmdHistoryStep(delta int) bool {
	n := len(m.cmdHistory)
	if n == 0 {
		return false
	}
	if m.cmdHistIdx >= n && strings.TrimSpace(m.cmdInput.Value()) != "" {
		return false
	}
	idx := m.cmdHistIdx + delta
	if idx < 0 {
		idx = 0
	}
	if idx > n {
		idx = n
	}
	m.cmdHistIdx = idx
	if idx == n {
		m.cmdInput.SetValue("")
	} else {
		m.cmdInput.SetValue(m.cmdHistory[idx])
	}
	m.cmdInput.CursorEnd()
	m.cmdSel = 0
	m.cmdError = ""
	return true
}

// matchingCommands returns primary commands for an empty query, otherwise
// all commands matching query with exact matches first, then prefix matches,
// then substring matches.
func matchingCommands(query string) []command {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		primary := make([]command, 0, len(commands))
		for _, c := range commands {
			if c.primary {
				primary = append(primary, c)
			}
		}
		return primary
	}
	var exact, prefix, contains []command
	for _, c := range commands {
		switch {
		case c.name == q:
			exact = append(exact, c)
		case strings.HasPrefix(c.name, q):
			prefix = append(prefix, c)
		case strings.Contains(c.name, q):
			contains = append(contains, c)
		}
	}
	return append(append(exact, prefix...), contains...)
}

// resolveCommand completes an incomplete command to the match at sel (clamped
// to the first match), keeping any trailing arguments.
func resolveCommand(raw string, sel int) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		matches := matchingCommands("")
		if len(matches) == 0 {
			return raw
		}
		if sel < 0 || sel >= len(matches) {
			sel = 0
		}
		return matches[sel].name
	}
	name := strings.ToLower(fields[0])
	for _, c := range commands {
		if c.name == name {
			fields[0] = name
			return strings.Join(fields, " ")
		}
	}
	if len(fields) > 1 {
		fields[0] = name
		return strings.Join(fields, " ")
	}
	if matches := matchingCommands(name); len(matches) > 0 {
		if sel < 0 || sel >= len(matches) {
			sel = 0
		}
		fields[0] = matches[sel].name
		return strings.Join(fields, " ")
	}
	fields[0] = name
	return strings.Join(fields, " ")
}

const maxCommandRows = 8

// commandWindow returns the visible slice of matches around sel so long
// filtered lists stay compact instead of filling the terminal.
func commandWindow(n, sel, max int) (start, end int) {
	if n <= max {
		return 0, n
	}
	if max < 1 {
		max = 1
	}
	if sel < 0 {
		sel = 0
	}
	if sel >= n {
		sel = n - 1
	}
	start = sel - max/2
	if start < 0 {
		start = 0
	}
	if start+max > n {
		start = n - max
	}
	return start, start + max
}

func (m Model) commandModalView() string {
	st := m.styles
	w := 60
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	m.cmdInput.SetWidth(inner - 2)

	var b strings.Builder
	b.WriteString(st.FuchsiaText.Bold(true).Render(":") + " " + m.cmdInput.View())
	b.WriteString("\n")

	if m.cmdError != "" {
		b.WriteString(st.ErrorText.Render("! " + m.cmdError))
		b.WriteString("\n")
	} else {
		matches := matchingCommands(m.cmdInput.Value())
		if len(matches) == 0 {
			b.WriteString(st.Faint.Render("no matching command"))
			b.WriteString("\n")
		}
		sel := m.cmdSel
		if sel < 0 || sel >= len(matches) {
			sel = 0
		}
		start, end := commandWindow(len(matches), sel, maxCommandRows)
		for i := start; i < end; i++ {
			c := matches[i]
			name := c.name
			desc := st.Dim.Render(c.desc)
			line := "  " + st.IndigoText.Render(name) + "  " + desc
			if i == sel {
				line = st.FuchsiaText.Bold(true).Render("› "+name) + "  " + desc
			}
			if ansi.StringWidth(line) > inner {
				line = ansi.Truncate(line, inner, "…")
			}
			b.WriteString(line)
			b.WriteString("\n")
		}
		if len(matches) > maxCommandRows {
			b.WriteString(st.Faint.Render(fmt.Sprintf("%d–%d of %d · type to narrow", start+1, end, len(matches))) + "\n")
		}
	}
	b.WriteString(st.ModalHint.Render("↑/↓ move · tab complete · enter run · esc cancel"))
	return st.CommandBox.Width(w).Render(b.String())
}

func (m Model) updateCommandKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch k {
	case "esc":
		m.modal = modalNone
		m.cmdInput.Blur()
		m.cmdError = ""
		return m, nil
	case "up":
		if !m.cmdHistoryStep(-1) {
			m.moveCmdSelection(-1)
		}
		return m, nil
	case "down":
		if !m.cmdHistoryStep(1) {
			m.moveCmdSelection(1)
		}
		return m, nil
	case "ctrl+p":
		m.moveCmdSelection(-1)
		return m, nil
	case "ctrl+n":
		m.moveCmdSelection(1)
		return m, nil
	case "tab":
		matches := matchingCommands(m.cmdInput.Value())
		if len(matches) > 0 {
			sel := m.cmdSel
			if sel < 0 || sel >= len(matches) {
				sel = 0
			}
			m.cmdInput.SetValue(matches[sel].name)
			m.cmdInput.CursorEnd()
			m.cmdSel = 0
		}
		m.cmdError = ""
		return m, nil
	case "enter":
		raw := resolveCommand(m.cmdInput.Value(), m.cmdSel)
		m.rememberCmd(raw)
		return m.runCommand(raw)
	}
	var cmd tea.Cmd
	m.cmdInput, cmd = m.cmdInput.Update(msg)
	m.cmdHistIdx = len(m.cmdHistory)
	m.cmdSel = 0
	m.cmdError = ""
	return m, cmd
}

// moveCmdSelection moves the command palette highlight, wrapping at the ends.
func (m *Model) moveCmdSelection(delta int) {
	n := len(matchingCommands(m.cmdInput.Value()))
	if n == 0 {
		m.cmdSel = 0
		return
	}
	m.cmdSel = (m.cmdSel + delta + n) % n
}

func (m Model) runCommand(raw string) (tea.Model, tea.Cmd) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		m.modal = modalNone
		m.cmdInput.Blur()
		return m, nil
	}
	name := strings.ToLower(fields[0])
	m.cmdInput.Blur()

	switch name {
	case "compose":
		m.modal = modalNone
		cmd := m.openCompose("new")
		return m, cmd
	case "reply-all":
		m.modal = modalNone
		if m.selectedThreadIdx() < 0 {
			m.toastNow("No conversation selected", true)
			return m, m.toastCmd()
		}
		return m, m.openCompose("reply-all")
	case "forward":
		m.modal = modalNone
		if m.selectedThreadIdx() < 0 {
			m.toastNow("No conversation selected", true)
			return m, m.toastCmd()
		}
		return m, m.openCompose("forward")
	case "block", "unblock":
		m.modal = modalNone
		addr := ""
		if len(fields) > 1 {
			addr = strings.Join(fields[1:], " ")
		}
		return m.blockSender(addr, name == "block")
	case "spam":
		m.modal = modalNone
		if len(fields) > 1 && strings.EqualFold(fields[1], "view") {
			return m.toggleSpamView()
		}
		return m.markSelectedSpam(true)
	case "spam-view":
		m.modal = modalNone
		return m.toggleSpamView()
	case "not-spam":
		m.modal = modalNone
		return m.markSelectedSpam(false)
	case "allow", "unallow":
		m.modal = modalNone
		addr := ""
		if len(fields) > 1 {
			addr = strings.Join(fields[1:], " ")
		}
		return m.allowSender(addr, name == "allow")
	case "rules":
		m.modal = modalRules
		m.rulesLoaded = false
		m.rulesErr = ""
		m.rulesSel = 0
		m.rulesAdding = false
		m.rulesAddErr = ""
		if m.liveInbox() {
			return m, m.loadRulesCmd()
		}
		m.rulesLoaded = true
		m.rulesAllowed = nil
		m.rulesBlocked = nil
		return m, nil
	case "irc", "chat":
		m.modal = modalNone
		m.cmdError = ""
		return m, m.openChat()
	case "raw":
		m.modal = modalNone
		i := m.selectedThreadIdx()
		if i < 0 || len(m.threads[i].Messages) == 0 {
			m.toastNow("No message selected", true)
			return m, m.toastCmd()
		}
		t := m.threads[i]
		last := t.Messages[len(t.Messages)-1]
		raw := last.Raw
		if raw == "" {
			raw = rawMessage(t, last)
		}
		m.rawText = raw
		m.rawPretty = false
		m.rawScroll = 0
		m.modal = modalRaw
		return m, nil
	case "read-all":
		m.modal = modalNone
		return m.markAllRead()
	case "first-unread", "first":
		m.modal = modalNone
		return m, m.jumpFirstUnread()
	case "contacts":
		m.modal = modalNone
		return m.openContacts()
	case "scheduled", "schedule":
		m.modal = modalScheduled
		m.scheduledSel = 0
		m.scheduledErr = ""
		m.scheduledLoaded = false
		if m.liveInbox() {
			if cmd := m.loadScheduledCmd(); cmd != nil {
				return m, cmd
			}
		}
		m.scheduledLoaded = true
		m.scheduled = nil
		return m, nil
	case "drafts":
		m.modal = modalDrafts
		m.draftSel = 0
		m.draftsErr = ""
		if m.liveInbox() {
			m.draftsLoaded = false
			return m, m.loadDraftsCmd()
		}
		m.draftsLoaded = true
		m.drafts = nil
		return m, nil
	case "saved", "searches":
		m.modal = modalSavedSearches
		m.savedSel = 0
		m.savedErr = ""
		m.savedLoaded = false
		if m.liveInbox() {
			if cmd := m.loadSavedSearchesCmd(); cmd != nil {
				return m, cmd
			}
		}
		m.savedLoaded = true
		m.savedSearches = nil
		m.savedHistory = reverseStrings(m.searchHistory)
		return m, nil
	case "sessions":
		m.modal = modalSessions
		m.sessionSel = 0
		m.sessionsErr = ""
		m.sessionsLoaded = false
		if m.liveInbox() {
			if cmd := m.loadSessionsCmd(); cmd != nil {
				return m, cmd
			}
		}
		m.sessionsLoaded = true
		m.sessions = nil
		m.sessionKeys = nil
		return m, nil
	case "templates":
		m.modal = modalTemplates
		m.templateSel = 0
		m.templatesErr = ""
		m.templatesLoaded = false
		m.templateReturnCompose = false
		if m.liveInbox() {
			if cmd := m.loadTemplatesCmd(); cmd != nil {
				return m, cmd
			}
		}
		m.templatesLoaded = true
		m.templates = nil
		return m, nil
	case "template":
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), fields[0]))
		sub := strings.Fields(rest)
		if len(sub) == 0 {
			m.cmdError = "usage: :template add <name> <body> · :template delete <name> · :templates"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
		switch strings.ToLower(sub[0]) {
		case "add":
			name, body, ok := parseTemplateAdd(rest)
			if !ok {
				m.cmdError = "usage: :template add <name> <body>"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			if len(name) > 40 {
				m.cmdError = "template name is too long (max 40 characters)"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			m.modal = modalNone
			m.cmdError = ""
			if !m.liveInbox() {
				m.toastNow("Templates are stored in live sessions", true)
				return m, m.toastCmd()
			}
			if _, ok := m.templateStore(); !ok {
				m.toastNow("Templates are unavailable", true)
				return m, m.toastCmd()
			}
			return m, m.saveTemplateCmd(name, body)
		case "delete", "rm":
			if len(sub) < 2 {
				m.cmdError = "usage: :template delete <name>"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			name := sub[1]
			m.modal = modalNone
			m.cmdError = ""
			if !m.liveInbox() {
				m.toastNow("Templates are stored in live sessions", true)
				return m, m.toastCmd()
			}
			if _, ok := m.templateStore(); !ok {
				m.toastNow("Templates are unavailable", true)
				return m, m.toastCmd()
			}
			return m, m.deleteTemplateCmd(name)
		default:
			m.cmdError = "usage: :template add <name> <body> · :template delete <name> · :templates"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
	case "save-search":
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), fields[0]))
		if name == "" {
			m.cmdError = "usage: :save-search <name>"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
		if len(name) > 40 {
			m.cmdError = "search name is too long (max 40 characters)"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
		if strings.TrimSpace(m.query) == "" {
			m.cmdError = "search for something first, then :save-search <name>"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
		m.modal = modalNone
		m.cmdError = ""
		if !m.liveInbox() {
			m.toastNow("Saved searches are stored in live sessions", true)
			return m, m.toastCmd()
		}
		if _, ok := m.searchStore(); !ok {
			m.toastNow("Saved searches are unavailable", true)
			return m, m.toastCmd()
		}
		return m, m.saveSearchCmd(name, m.query)
	case "retry":
		m.modal = modalNone
		return m.retrySelectedFailed()
	case "refresh":
		m.modal = modalNone
		m.busy = true
		m.busyWhat = "refresh"
		if m.liveInbox() {
			return m, tea.Batch(m.spinner.Tick, m.reloadThreadsCmd(m.query))
		}
		done := tea.Tick(800*time.Millisecond, func(time.Time) tea.Msg {
			return refreshDoneMsg{}
		})
		return m, tea.Batch(m.spinner.Tick, done)
	case "keys":
		if len(fields) > 1 {
			return m.runKeysCommand(fields)
		}
		m.modal = modalKeys
		if m.liveInbox() {
			m.keysLoaded = false
			m.keysErr = ""
			return m, m.loadKeysCmd()
		}
		return m, nil
	case "recovery":
		m.modal = modalNone
		if m.liveInbox() {
			return m, m.generateRecoveryCodesCmd()
		}
		m.recoveryCodes = labRecoveryCodes(8)
		m.recoveryFor = ""
		m.recoveryCount = len(m.recoveryCodes)
		m.modal = modalRecovery
		return m, nil
	case "recover":
		if len(fields) < 2 {
			m.cmdError = "usage: :recover <username>"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
		username := strings.ToLower(strings.TrimSpace(fields[1]))
		if m.liveInbox() {
			if !m.account.IsOwner {
				m.cmdError = "owner only — only the server owner can mint recovery codes"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			m.modal = modalNone
			m.cmdError = ""
			return m, m.mintRecoveryForCmd(username)
		}
		m.recoveryCodes = labRecoveryCodes(1)
		m.recoveryFor = username
		m.modal = modalRecovery
		return m, nil
	case "settings":
		return m.openSettings()
	case "activity":
		m.activityFilter = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), fields[0]))
		m.modal = modalActivity
		m.activityLoaded = false
		m.activityErr = ""
		if m.liveInbox() {
			return m, m.loadActivityCmd()
		}
		m.activity = labActivity()
		m.activityLoaded = true
		return m, nil
	case "delete-thread", "delete-mail":
		m.modal = modalNone
		return m.deleteSelectedThread()
	case "delete":
		if m.liveInbox() && m.account.IsOwner {
			m.cmdError = "the owner account can't be deleted from the TUI"
			m.modal = modalCommand
			return m, m.cmdInput.Focus()
		}
		m.modal = modalDeleteAccount
		m.deleteBusy = false
		m.deleteErr = ""
		m.deleteInput.SetValue("")
		return m, m.deleteInput.Focus()
	case "audit":
		if m.liveInbox() {
			if !m.account.IsOwner {
				m.cmdError = "owner only — only the server owner can open the audit console"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			m.modal = modalAudit
			m.auditLoaded = false
			m.auditErr = ""
			if cmd := m.loadAuditCmd(); cmd != nil {
				return m, cmd
			}
			m.audit = AuditInfo{}
			m.auditLoaded = true
			return m, nil
		}
		m.audit = labAudit()
		m.auditLoaded = true
		m.auditErr = ""
		m.modal = modalAudit
		return m, nil
	case "users":
		if m.liveInbox() {
			if !m.account.IsOwner {
				m.cmdError = "owner only — only the server owner can list accounts"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			m.modal = modalUsers
			m.usersLoaded = false
			m.usersErr = ""
			return m, m.loadUsersCmd()
		}
		m.users = []UserInfo{
			{Username: m.account.Username, IsOwner: true, CreatedAt: time.Now().AddDate(0, 0, -7), KeyCount: 2, RecoveryCount: 0},
			{Username: "maya", IsOwner: false, CreatedAt: time.Now().AddDate(0, 0, -2), KeyCount: 1, RecoveryCount: 8},
		}
		m.usersLoaded = true
		m.usersErr = ""
		m.modal = modalUsers
		return m, nil
	case "invite":
		if m.liveInbox() {
			if !m.account.IsOwner {
				m.cmdError = "owner only — ask the server owner for an invite code"
				m.modal = modalCommand
				return m, m.cmdInput.Focus()
			}
			m.modal = modalNone
			m.cmdError = ""
			return m, m.mintInviteCmd()
		}
		m.mintCode()
		m.inviteSeq++
		m.modal = modalInvite
		return m, inviteTickCmd(m.inviteSeq)
	case "help":
		m.modal = modalHelp
		return m, nil
	case "q", "qa", "quit":
		m.modal = modalNone
		return m.quitSession()
	}
	m.cmdError = "unknown command: " + name
	m.modal = modalCommand
	return m, m.cmdInput.Focus()
}

func (m Model) sshPort() string {
	if m.sshPortValue != "" {
		return m.sshPortValue
	}
	return SSHPort
}

// mailDomain is the domain part of the signed-in address, falling back to
// the default domain in the lab.
func (m Model) mailDomain() string {
	if i := strings.Index(m.account.Email, "@"); i >= 0 && i+1 < len(m.account.Email) {
		return m.account.Email[i+1:]
	}
	return Domain
}

// ---------- raw ----------

func rawMessage(t Thread, msg Message) string {
	var b strings.Builder
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	add("From", mail.FormatAddress(msg.FromName, msg.FromEmail))
	add("To", msg.To)
	add("Cc", msg.CC)
	add("Bcc", msg.BCC)
	add("Subject", t.Subject)
	add("Date", msg.Date)
	add("Status", msg.Status)
	if msg.Delivery != "" {
		detail := msg.Delivery
		if msg.DeliveryError != "" {
			detail += " — " + msg.DeliveryError
		}
		add("Delivery", detail)
	}
	add("Error", msg.Error)
	if strings.TrimSpace(msg.Body) != "" {
		b.WriteString("\n" + msg.Body)
	}
	return strings.TrimRight(b.String(), "\n")
}

func wrapRawLine(line string, width int, style lipgloss.Style) []string {
	if width < 1 {
		width = 1
	}
	if line == "" {
		return []string{""}
	}
	return strings.Split(lipgloss.NewStyle().Width(width).Render(style.Render(line)), "\n")
}

func (m Model) rawDisplayLines(width int, pretty bool) []string {
	st := m.styles
	rawLines := strings.Split(m.rawText, "\n")
	out := make([]string, 0, len(rawLines))
	inHeaders := pretty
	for _, line := range rawLines {
		if !pretty {
			out = append(out, wrapRawLine(line, width, st.Body)...)
			continue
		}
		if inHeaders && strings.TrimSpace(line) == "" {
			inHeaders = false
			out = append(out, "")
			continue
		}
		if inHeaders {
			if key, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(key) != "" {
				styled := st.FieldLabelOn.Render(strings.TrimSpace(key)+":") + st.Body.Render(" "+strings.TrimSpace(value))
				out = append(out, strings.Split(lipgloss.NewStyle().Width(width).Render(styled), "\n")...)
				continue
			}
		}
		out = append(out, wrapRawLine(line, width, st.Body)...)
	}
	return out
}

func (m Model) rawViewport() (int, int, []string) {
	w := 88
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	maxLines := m.height - 10
	if maxLines < 6 {
		maxLines = 6
	}
	return w, maxLines, m.rawDisplayLines(w-6, m.rawPretty)
}

func (m Model) updateRawKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch k {
	case "esc", "q", "enter", "?":
		m.modal = modalNone
		m.rawPretty = false
		m.rawScroll = 0
		return m, nil
	case "p":
		m.rawPretty = !m.rawPretty
		m.rawScroll = 0
		return m, nil
	}
	_, maxLines, lines := m.rawViewport()
	maxScroll := len(lines) - maxLines
	if maxScroll < 0 {
		maxScroll = 0
	}
	switch k {
	case "up", "k":
		if m.rawScroll > 0 {
			m.rawScroll--
		}
	case "down", "j":
		if m.rawScroll < maxScroll {
			m.rawScroll++
		}
	case "pgup":
		m.rawScroll -= maxLines
	case "pgdown":
		m.rawScroll += maxLines
	case "g", "home":
		m.rawScroll = 0
	case "G", "end":
		m.rawScroll = maxScroll
	}
	if m.rawScroll < 0 {
		m.rawScroll = 0
	}
	if m.rawScroll > maxScroll {
		m.rawScroll = maxScroll
	}
	return m, nil
}

func (m Model) rawModalView() string {
	st := m.styles
	w, maxLines, lines := m.rawViewport()
	start := m.rawScroll
	maxScroll := len(lines) - maxLines
	if maxScroll < 0 {
		maxScroll = 0
	}
	if start < 0 {
		start = 0
	}
	if start > maxScroll {
		start = maxScroll
	}
	end := start + maxLines
	if end > len(lines) {
		end = len(lines)
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Raw message"))
	mode := "raw"
	if m.rawPretty {
		mode = "pretty headers"
	}
	b.WriteString("  " + st.Dim.Render("· "+mode) + "\n\n")
	for _, line := range lines[start:end] {
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	hint := "↑/↓ scroll · p pretty/raw · esc close"
	if len(lines) > maxLines {
		hint = fmt.Sprintf("%d–%d of %d · %s", start+1, end, len(lines), hint)
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- contacts ----------

type Contact struct {
	Name  string
	Addr  string
	Count int
}

// ContactsFromThreads builds the contact list used by the TUI and command
// mode from a user's mail history.
func ContactsFromThreads(threads []Thread, self string) []Contact {
	return contactsFromThreads(threads, self)
}

func contactsFromThreads(threads []Thread, self string) []Contact {
	self = strings.ToLower(strings.TrimSpace(self))
	byAddr := map[string]*Contact{}
	add := func(name, addr string) {
		addr = strings.ToLower(strings.TrimSpace(addr))
		if addr == "" || addr == self {
			return
		}
		c := byAddr[addr]
		if c == nil {
			c = &Contact{Addr: addr}
			byAddr[addr] = c
		}
		if name != "" {
			c.Name = strings.TrimSpace(name)
		}
		c.Count++
	}
	for _, t := range threads {
		for _, msg := range t.Messages {
			add(msg.FromName, msg.FromEmail)
			for _, field := range []string{msg.To, msg.CC, msg.BCC} {
				for _, a := range addressField(field) {
					add("", a)
				}
			}
		}
	}
	out := make([]Contact, 0, len(byAddr))
	for _, c := range byAddr {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Addr < out[j].Addr
	})
	return out
}

func (m Model) contactsModalView() string {
	st := m.styles
	w := 68
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	maxRows := m.height - 12
	if maxRows < 3 {
		maxRows = 3
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Contacts"))
	b.WriteString("  " + st.Dim.Render("· people you've mailed with") + "\n\n")
	if len(m.contacts) == 0 {
		b.WriteString(st.Dim.Render("No contacts yet — send or receive mail to build this list."))
	} else {
		for i, c := range m.contacts {
			if i >= maxRows {
				b.WriteString(st.Dim.Render(fmt.Sprintf("… and %d more", len(m.contacts)-maxRows)))
				b.WriteString("\n")
				break
			}
			line := st.IndigoText.Render(padRight(c.Addr, max(12, inner-18)))
			if c.Name != "" {
				line = st.Bold.Render(c.Name) + " " + st.Dim.Render("<"+c.Addr+">")
			}
			b.WriteString("  " + ansi.Truncate(line, inner-8, "…") + " " + st.Faint.Render(fmt.Sprintf("(%d)", c.Count)) + "\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(st.ModalHint.Render("esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- drafts ----------

func (m Model) draftsModalView() string {
	st := m.styles
	w := 72
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	maxRows := m.height - 14
	if maxRows < 3 {
		maxRows = 3
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Drafts"))
	b.WriteString("  " + st.Dim.Render("· saved compose drafts") + "\n\n")
	switch {
	case !m.liveInbox():
		b.WriteString(st.Dim.Render("Drafts are saved in live sessions."))
	case !m.draftsLoaded && m.draftsErr == "":
		b.WriteString(st.Dim.Render("loading drafts…"))
	case m.draftsErr != "":
		b.WriteString(st.ErrorText.Render("! " + m.draftsErr))
	case len(m.drafts) == 0:
		b.WriteString(st.Dim.Render("No drafts yet — close a compose with esc and it's saved here."))
	default:
		sel := m.draftSel
		if sel < 0 || sel >= len(m.drafts) {
			sel = 0
		}
		for i, d := range m.drafts {
			if i >= maxRows {
				b.WriteString(st.Dim.Render(fmt.Sprintf("… and %d more", len(m.drafts)-maxRows)) + "\n")
				break
			}
			subj := strings.TrimSpace(d.Subject)
			if subj == "" {
				subj = "(no subject)"
			}
			to := strings.TrimSpace(d.To)
			if to == "" {
				to = "(no recipient)"
			}
			when := FormatListTimeIn(d.Updated, time.Now(), m.location())
			if i == sel {
				b.WriteString(st.FuchsiaText.Bold(true).Render("› ") + st.SubjectSel.Render(ansi.Truncate(subj, inner-12, "…")) + " " + st.Time.Render(when) + "\n")
			} else {
				b.WriteString("  " + st.SubjectRead.Render(ansi.Truncate(subj, inner-12, "…")) + " " + st.Time.Render(when) + "\n")
			}
			b.WriteString("    " + st.Dim.Render("to "+ansi.Truncate(to, inner-6, "…")) + "\n")
		}
	}
	b.WriteString("\n")
	hint := "esc close"
	if m.liveInbox() && len(m.drafts) > 0 {
		hint = "↑/↓ move · enter resume · h history · d delete · esc close"
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- mail rules ----------

type ruleRow struct {
	addr  string
	allow bool
}

func (m Model) rulesRows() []ruleRow {
	rows := make([]ruleRow, 0, len(m.rulesAllowed)+len(m.rulesBlocked))
	for _, addr := range m.rulesAllowed {
		rows = append(rows, ruleRow{addr: addr, allow: true})
	}
	for _, addr := range m.rulesBlocked {
		rows = append(rows, ruleRow{addr: addr})
	}
	return rows
}

func (m *Model) clampRulesSelection() {
	n := len(m.rulesRows())
	if n == 0 {
		m.rulesSel = 0
		return
	}
	if m.rulesSel >= n {
		m.rulesSel = n - 1
	}
	if m.rulesSel < 0 {
		m.rulesSel = 0
	}
}

func (m Model) updateRulesKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.rulesAdding {
		switch k {
		case "esc":
			m.rulesAdding = false
			m.rulesAddErr = ""
			m.rulesInput.SetValue("")
			m.rulesInput.Blur()
			return m, nil
		case "enter":
			addr := strings.TrimSpace(m.rulesInput.Value())
			if addr == "" {
				m.rulesAddErr = "enter an email address or @domain"
				return m, nil
			}
			m.rulesAdding = false
			m.rulesAddErr = ""
			m.rulesInput.SetValue("")
			m.rulesInput.Blur()
			if m.rulesAddBlock {
				return m.blockSender(addr, true)
			}
			return m.allowSender(addr, true)
		}
		var cmd tea.Cmd
		m.rulesInput, cmd = m.rulesInput.Update(msg)
		return m, cmd
	}
	switch k {
	case "esc", "q", "enter":
		m.modal = modalNone
		m.rulesAdding = false
		m.rulesAddErr = ""
		return m, nil
	case "up", "k":
		if m.rulesSel > 0 {
			m.rulesSel--
		}
	case "down", "j":
		if m.rulesSel < len(m.rulesRows())-1 {
			m.rulesSel++
		}
	case "a", "b":
		m.rulesAdding = true
		m.rulesAddBlock = k == "b"
		m.rulesAddErr = ""
		m.rulesInput.SetValue("")
		m.rulesInput.CursorEnd()
		cmd := m.rulesInput.Focus()
		return m, cmd
	case "d", "delete", "backspace":
		rows := m.rulesRows()
		if len(rows) == 0 {
			return m, nil
		}
		m.clampRulesSelection()
		row := rows[m.rulesSel]
		if row.allow {
			return m.allowSender(row.addr, false)
		}
		return m.blockSender(row.addr, false)
	case "r":
		if m.liveInbox() {
			m.rulesLoaded = false
			m.rulesErr = ""
			return m, m.loadRulesCmd()
		}
	}
	return m, nil
}

func (m Model) rulesModalView() string {
	st := m.styles
	w := 68
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	maxRows := m.height - 16
	if maxRows < 2 {
		maxRows = 2
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Mail rules"))
	b.WriteString("  " + st.Dim.Render("· allowlist & blocklist") + "\n\n")
	if !m.liveInbox() {
		b.WriteString(st.Dim.Render("Rules are managed in live sessions."))
	} else if !m.rulesLoaded && m.rulesErr == "" {
		b.WriteString(st.Dim.Render("loading rules…"))
	} else if m.rulesErr != "" {
		b.WriteString(st.ErrorText.Render("! " + m.rulesErr))
	} else {
		m.clampRulesSelection()
		idx := 0
		section := func(title, empty string, items []string, allow bool) {
			b.WriteString(st.FieldLabelOn.Render(title))
			b.WriteString("\n")
			if len(items) == 0 {
				b.WriteString("  " + st.Dim.Render(empty) + "\n")
				return
			}
			shown := 0
			for _, item := range items {
				if shown >= maxRows {
					b.WriteString("  " + st.Dim.Render(fmt.Sprintf("… and %d more", len(items)-maxRows)) + "\n")
					break
				}
				marker := "  "
				style := st.IndigoText
				if idx == m.rulesSel && !m.rulesAdding {
					marker = st.FuchsiaText.Bold(true).Render("› ")
					style = st.SubjectSel
				}
				b.WriteString(marker + style.Render(ansi.Truncate(item, inner-2, "…")) + "\n")
				idx++
				shown++
			}
		}
		section("Allowlist — trusted senders skip the spam filter", "none yet — press a to add one", m.rulesAllowed, true)
		b.WriteString("\n")
		section("Blocklist — mail from these senders is dropped", "none yet — press b to add one", m.rulesBlocked, false)
	}
	b.WriteString("\n")
	if m.rulesAdding {
		label := "Add allowlist entry — address or @domain"
		if m.rulesAddBlock {
			label = "Add blocklist entry — address or @domain"
		}
		b.WriteString(st.FieldLabelOn.Render(label) + "\n")
		b.WriteString("  " + m.rulesInput.View() + "\n")
		if m.rulesAddErr != "" {
			b.WriteString(st.ErrorText.Render("! "+m.rulesAddErr) + "\n")
		}
		b.WriteString(st.ModalHint.Render("enter save · esc cancel"))
	} else {
		b.WriteString(st.ModalHint.Render("↑/↓ move · a allow · b block · d remove · esc close"))
	}
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- disconnected ----------

func (m Model) disconnectedView() string {
	st := m.styles
	w := 56
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	var b strings.Builder
	b.WriteString(centerIn(st.ModalTitle.Render("Disconnected"), w-6) + "\n\n")
	b.WriteString(centerIn(st.Dim.Render("Connection to "+Domain+" closed."), w-6) + "\n")
	b.WriteString(centerIn(st.Dim.Render("Your inbox is safe. Mail keeps arriving."), w-6) + "\n\n")
	b.WriteString(centerIn(st.IndigoText.Render("press any key to reconnect"), w-6))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- toast ----------

func (m Model) toastView() string {
	st := m.styles
	text := m.toast
	style := st.ToastBox
	if m.toastErr {
		text = "! " + text
		style = style.BorderForeground(st.Red)
	} else {
		text = "✓ " + text
	}
	if m.width-10 > 0 {
		text = ansi.Truncate(text, m.width-10, "…")
	}
	return style.Render(text)
}
