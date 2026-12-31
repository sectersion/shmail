package tui

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type toastExpiredMsg struct{ seq int }

type refreshDoneMsg struct{}

type sendDoneMsg struct {
	mode     string
	threadID string
	to       string
	subject  string
	body     string
}

// ---------- help ----------

func (m Model) helpModalView() string {
	st := m.styles
	w := 76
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
	b.WriteString("\n\n")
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
	const gap = 4
	total := 0
	for i, w := range widths {
		total += w
		if i > 0 {
			total += gap
		}
	}
	if total > inner {
		return strings.Join(cols, "\n\n")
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
	if m.liveInbox() {
		switch {
		case !m.keysLoaded && m.keysErr == "":
			b.WriteString(st.Dim.Render("loading keys…"))
		case m.keysErr != "":
			b.WriteString(st.ErrorText.Render(m.keysErr))
		case len(m.sshKeys) == 0:
			b.WriteString(st.Dim.Render("No keys on this account yet."))
		default:
			for i, k := range m.sshKeys {
				label := k.Label
				if label == "" {
					label = fmt.Sprintf("key %d", i+1)
				}
				note := "added " + k.Added.Local().Format("Jan 2, 2006")
				if k.Current {
					note += " · this session"
				}
				keyLine(i+1, label, k.Type, k.Fingerprint, note)
			}
		}
	} else {
		keyLine(1, KeyLabel, KeyType, KeyFP, "added Dec 24, 2026 · this session")
		keyLine(2, "yubikey-5c", "ed25519", "SHA256:Qw3r…7LmZ", "added Dec 29, 2026 · backup key")
	}

	b.WriteString("\n")
	note := st.WarnBox.Width(inner).Render(st.WarnText.Render("No recovery codes yet.") + " " +
		st.Dim.Render("If you lose every key on this account you lose access. Add a second key on another machine with :keys add."))
	b.WriteString(note)
	b.WriteString("\n\n")
	b.WriteString(st.ModalHint.Render(":keys add <public key> · esc close"))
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
	m.inviteExpires = time.Time{}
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
		expiry = "single use · expires at " + m.inviteExpires.Local().Format("3:04 PM")
	}
	b.WriteString(centerIn(codeStyle.Render(code), inner) + "\n\n")
	b.WriteString(centerIn(st.Dim.Render(expiry), inner) + "\n\n")

	cmd := "ssh register@" + m.mailDomain() + " -p " + SSHPort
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
}

// matchingCommands returns commands matching query, exact matches first, then
// prefix matches, then substring matches.
func matchingCommands(query string) []command {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return commands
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

func (m Model) commandModalView() string {
	st := m.styles
	w := 64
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
		b.WriteString(st.ErrorText.Render(m.cmdError))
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
		for i, c := range matches {
			name := c.name
			desc := st.Dim.Render(c.desc)
			if i == sel {
				b.WriteString(st.FuchsiaText.Bold(true).Render("› "+name) + "  " + desc)
			} else {
				b.WriteString("  " + st.IndigoText.Render(name) + "  " + desc)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")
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
	case "up", "ctrl+p":
		m.moveCmdSelection(-1)
		return m, nil
	case "down", "ctrl+n":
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
		return m.runCommand(resolveCommand(m.cmdInput.Value(), m.cmdSel))
	}
	var cmd tea.Cmd
	m.cmdInput, cmd = m.cmdInput.Update(msg)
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
		if m.liveInbox() {
			m.modal = modalNone
			m.toastNow("Sending isn't wired up yet", true)
			return m, m.toastCmd()
		}
		m.modal = modalNone
		cmd := m.openCompose("new")
		return m, cmd
	case "refresh":
		m.modal = modalNone
		m.busy = true
		m.busyWhat = "refresh"
		if m.liveInbox() {
			return m, tea.Batch(m.spinner.Tick, m.loadThreadsCmd(m.query))
		}
		done := tea.Tick(800*time.Millisecond, func(time.Time) tea.Msg {
			return refreshDoneMsg{}
		})
		return m, tea.Batch(m.spinner.Tick, done)
	case "keys":
		m.modal = modalKeys
		if m.liveInbox() {
			m.keysLoaded = false
			m.keysErr = ""
			return m, m.loadKeysCmd()
		}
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
		m.modal = modalInvite
		return m, nil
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

// mailDomain is the domain part of the signed-in address, falling back to
// the default domain in the lab.
func (m Model) mailDomain() string {
	if i := strings.Index(m.account.Email, "@"); i >= 0 && i+1 < len(m.account.Email) {
		return m.account.Email[i+1:]
	}
	return Domain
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
