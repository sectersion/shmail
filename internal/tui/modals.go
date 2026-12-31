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
	keyLine(1, KeyLabel, KeyType, KeyFP, "added Dec 24, 2026 · this session")
	keyLine(2, "yubikey-5c", "ed25519", "SHA256:Qw3r…7LmZ", "added Dec 29, 2026 · backup key")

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
	b.WriteString(centerIn(codeStyle.Render(code), inner) + "\n\n")
	b.WriteString(centerIn(st.Dim.Render("single use · expires in 15 minutes"), inner) + "\n\n")

	cmd := "ssh register@" + Domain + " -p " + SSHPort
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
	m.cmdInput.SetValue("")
}

func (m Model) matchingCommands() []command {
	q := strings.ToLower(strings.TrimSpace(m.cmdInput.Value()))
	var out []command
	for _, c := range commands {
		if q == "" || strings.HasPrefix(c.name, q) || strings.Contains(c.name, q) {
			out = append(out, c)
		}
	}
	return out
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
		matches := m.matchingCommands()
		if len(matches) == 0 {
			b.WriteString(st.Faint.Render("no matching command"))
			b.WriteString("\n")
		}
		for i, c := range matches {
			name := c.name
			desc := st.Dim.Render(c.desc)
			if i == 0 {
				b.WriteString(st.FuchsiaText.Bold(true).Render("› "+name) + "  " + desc)
			} else {
				b.WriteString("  " + st.IndigoText.Render(name) + "  " + desc)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(st.ModalHint.Render("tab complete · enter run · esc cancel"))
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
	case "tab":
		if matches := m.matchingCommands(); len(matches) > 0 {
			m.cmdInput.SetValue(matches[0].name)
			m.cmdInput.CursorEnd()
		}
		m.cmdError = ""
		return m, nil
	case "enter":
		return m.runCommand(m.cmdInput.Value())
	}
	var cmd tea.Cmd
	m.cmdInput, cmd = m.cmdInput.Update(msg)
	m.cmdError = ""
	return m, cmd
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
	case "refresh":
		m.modal = modalNone
		m.busy = true
		m.busyWhat = "refresh"
		done := tea.Tick(800*time.Millisecond, func(time.Time) tea.Msg {
			return refreshDoneMsg{}
		})
		return m, tea.Batch(m.spinner.Tick, done)
	case "keys":
		m.modal = modalKeys
		return m, nil
	case "invite":
		m.mintCode()
		m.modal = modalInvite
		return m, nil
	case "help":
		m.modal = modalHelp
		return m, nil
	case "quit":
		m.modal = modalDisconnected
		return m, nil
	}
	m.cmdError = "unknown command: " + name
	m.modal = modalCommand
	return m, m.cmdInput.Focus()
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
