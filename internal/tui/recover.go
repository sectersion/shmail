package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sectersion/shmail/internal/mail"
)

const (
	recoverStepUsername = iota
	recoverStepCode
	recoverStepDone
)

// RecoverBackend is the real account-recovery service behind recover@. It
// validates the username, redeems the one-time code, and enrolls the session's
// public key.
type RecoverBackend interface {
	// CheckRecoverUsername reports whether username exists.
	CheckRecoverUsername(username string) error
	// Recover burns code and enrolls the session's key on the account.
	Recover(username, code string) (Account, error)
	// KeyInfo describes the public key offered for this SSH session.
	KeyInfo() (keyType, fingerprint string)
	// Domain is the mail domain accounts live under.
	Domain() string
}

type recoverCheckedMsg struct {
	kind     string
	username string
	err      error
}

type recoverDoneMsg struct {
	account  Account
	username string
	err      error
}

type recoverState struct {
	step     int
	username textinput.Model
	code     textinput.Model
	err      string
	account  Account
	keyType  string
	keyFP    string
}

// NewRecoverState builds the recovery wizard inputs.
func NewRecoverState(st Styles) recoverState {
	return recoverState{
		step:     recoverStepUsername,
		username: newInput(st, "yourname", 30),
		code:     newInput(st, "XXXX-XXXX-XXXX", 24),
	}
}

// NewRecoverSession builds a recovery-only model backed by a real backend.
func NewRecoverSession(backend RecoverBackend) Model {
	m := NewLab()
	m.threads = nil
	m.account = Account{}
	m.recoverBackend = backend
	m.recoverDomain = backend.Domain()
	if p, ok := backend.(interface{ Port() string }); ok {
		m.sshPortValue = p.Port()
	}
	m.recover = NewRecoverState(m.styles)
	m.recover.keyType, m.recover.keyFP = backend.KeyInfo()
	m.screen = screenRecover
	m.initCmd = m.recover.username.Focus()
	return m
}

func (m Model) handleRecoverKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.busy {
		return m, nil
	}

	switch m.recover.step {
	case recoverStepUsername:
		switch k {
		case "enter":
			return m.submitRecoverUsername()
		}
		var cmd tea.Cmd
		m.recover.username, cmd = m.recover.username.Update(msg)
		m.recover.err = ""
		return m, cmd

	case recoverStepCode:
		switch k {
		case "esc":
			m.recover.step = recoverStepUsername
			m.recover.err = ""
			m.recover.code.Blur()
			return m, tea.Batch(m.recover.username.Focus(), clearScreenCmd())
		case "enter":
			return m.submitRecoverCode()
		}
		var cmd tea.Cmd
		m.recover.code, cmd = m.recover.code.Update(msg)
		m.recover.err = ""
		return m, cmd

	case recoverStepDone:
		switch k {
		case "enter":
			return m, tea.Quit
		case "r":
			m.recover.step = recoverStepUsername
			m.recover.err = ""
			m.recover.account = Account{}
			m.recover.username.SetValue("")
			m.recover.code.SetValue("")
			m.recover.code.Blur()
			return m, tea.Batch(m.recover.username.Focus(), clearScreenCmd())
		case "esc":
			m.recover.step = recoverStepCode
			m.recover.err = ""
			return m, tea.Batch(m.recover.code.Focus(), clearScreenCmd())
		}
	}
	return m, nil
}

func (m Model) handleRecoverPaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	var cmd tea.Cmd
	switch m.recover.step {
	case recoverStepUsername:
		m.recover.username, cmd = m.recover.username.Update(tea.PasteMsg{Content: pasteUsername(msg.Content)})
	case recoverStepCode:
		m.recover.code, cmd = m.recover.code.Update(tea.PasteMsg{Content: pasteRecoveryCode(msg.Content)})
	default:
		return m, nil
	}
	m.recover.err = ""
	return m, tea.Batch(cmd, clearScreenCmd())
}

func (m Model) submitRecoverUsername() (tea.Model, tea.Cmd) {
	uname := mail.NormalizeUsername(m.recover.username.Value())
	if uname == "" {
		m.recover.err = "enter your username"
		return m, nil
	}
	if err := mail.ValidateUsername(uname); err != nil {
		m.recover.err = "that doesn't look like a username — check the spelling"
		return m, nil
	}
	m.recover.username.SetValue(uname)
	m.recover.err = ""
	m.busy = true
	m.busyWhat = "recover-user"
	backend := m.recoverBackend
	check := func() tea.Msg {
		return recoverCheckedMsg{kind: "username", username: uname, err: backend.CheckRecoverUsername(uname)}
	}
	return m, tea.Batch(m.spinner.Tick, check)
}

func (m Model) submitRecoverCode() (tea.Model, tea.Cmd) {
	code := mail.NormalizeRecoveryCode(m.recover.code.Value())
	if err := mail.ValidateRecoveryCode(code); err != nil {
		m.recover.err = "that doesn't look like a recovery code — format is XXXX-XXXX-XXXX"
		return m, nil
	}
	m.recover.code.SetValue(code)
	m.recover.err = ""
	m.busy = true
	m.busyWhat = "recover"
	backend := m.recoverBackend
	uname := mail.NormalizeUsername(m.recover.username.Value())
	done := func() tea.Msg {
		acct, err := backend.Recover(uname, code)
		return recoverDoneMsg{account: acct, username: uname, err: err}
	}
	return m, tea.Batch(m.spinner.Tick, done)
}

func (m *Model) finishRecoverCheck(msg recoverCheckedMsg) tea.Cmd {
	m.busy = false
	m.busyWhat = ""
	m.recover.err = ""
	if msg.err != nil {
		m.recover.err = msg.err.Error()
		return nil
	}
	if msg.kind == "username" {
		m.recover.step = recoverStepCode
		m.recover.code.SetValue("")
		return tea.Batch(m.recover.code.Focus(), clearScreenCmd())
	}
	return nil
}

func (m Model) finishRecoverDone(msg recoverDoneMsg) Model {
	m.busy = false
	m.busyWhat = ""
	if msg.err != nil {
		m.recover.err = msg.err.Error()
		return m
	}
	m.recover.err = ""
	m.recover.step = recoverStepDone
	m.recover.account = msg.account
	return m
}

// ---------- recover view ----------

func (m Model) recoverView() string {
	st := m.styles
	w := 72
	if m.width-4 < w {
		w = m.width - 4
	}
	if w < 36 {
		w = 36
	}
	inner := w - 6

	logo := st.Logo.Render("shmail") + "  " + st.Dim.Render("email over SSH")
	steps := m.recoverStepsView(inner)

	var content string
	for level := 0; level < 3; level++ {
		tiny := level >= 2
		var card string
		switch m.recover.step {
		case recoverStepUsername:
			card = m.recoverUsernameView(inner, tiny)
		case recoverStepCode:
			card = m.recoverCodeView(inner, tiny)
		default:
			card = m.recoverDoneView(inner, tiny)
		}
		boxStyle := st.CheckBox
		if level > 0 {
			boxStyle = boxStyle.Padding(0, 2)
		}
		box := boxStyle.Width(w).Render(card)
		if level == 0 {
			content = lipgloss.JoinVertical(lipgloss.Center, logo, "", steps, "", box)
		} else {
			content = lipgloss.JoinVertical(lipgloss.Center, logo, steps, box)
		}
		if m.height == 0 || lipgloss.Height(content) <= m.height {
			break
		}
	}
	if m.height > 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
	}
	return content
}

func (m Model) recoverStepsView(width int) string {
	st := m.styles
	labels := []string{"account", "code", "done"}
	parts := make([]string, 0, len(labels)*2-1)
	for i, l := range labels {
		label := fmt.Sprintf("%d %s", i+1, l)
		switch {
		case i == m.recover.step:
			parts = append(parts, st.FuchsiaText.Bold(true).Render("● "+label))
		case i < m.recover.step:
			parts = append(parts, st.GreenText.Render("✓ "+label))
		default:
			parts = append(parts, st.Faint.Render("○ "+label))
		}
		if i < len(labels)-1 {
			parts = append(parts, st.Faint.Render("───"))
		}
	}
	line := strings.Join(parts, " ")
	if ansiWidth(line) > width {
		return ansiTruncate(line, width)
	}
	return centerIn(line, width)
}

func (m Model) recoverStatusView(inner int, busyLabel string) string {
	st := m.styles
	var lines []string
	switch {
	case m.busy && m.busyWhat != "":
		lines = []string{st.Spinner.Render(m.spinner.View()) + " " + st.Dim.Render(busyLabel)}
	case m.recover.err != "":
		lines = strings.Split(st.ErrorText.Width(inner).Render("! "+m.recover.err), "\n")
	}
	for len(lines) < 2 {
		lines = append(lines, "")
	}
	if len(lines) > 2 {
		lines = lines[:2]
		lines[1] = ansiTruncate(lines[1], inner)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (m Model) recoverDomainOr() string {
	if m.recoverDomain != "" {
		return m.recoverDomain
	}
	return Domain
}

func (m Model) recoverUsernameView(inner int, tiny bool) string {
	st := m.styles
	domain := m.recoverDomainOr()
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Recover your account") + "\n")
	b.WriteString(st.Dim.Render("Use a one-time recovery code to add this SSH key to\nyour account.") + "\n\n")
	b.WriteString(st.FieldLabelOn.Render("username") + "\n")
	suffix := "@" + domain
	suffixW := ansiWidth(suffix) + 4
	inputW := inner - suffixW
	if inputW < 10 {
		inputW = 10
	}
	m.recover.username.SetWidth(inputW)
	line := m.recover.username.View() + " " + st.Faint.Render(suffix)
	b.WriteString(ansiTruncate(line, inner) + "\n")
	b.WriteString(m.recoverStatusView(inner, "checking account…"))
	if !tiny {
		b.WriteString(st.Faint.Render("lost your key? the owner can mint a one-time code for you.") + "\n\n")
	}
	b.WriteString(st.ModalHint.Render("enter continue · ctrl+c quit"))
	return b.String()
}

func (m Model) recoverCodeView(inner int, tiny bool) string {
	st := m.styles
	domain := m.recoverDomainOr()
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Enter a recovery code") + "\n")
	b.WriteString(st.Dim.Render("Recovery codes are one-time. Entering one adds the SSH key\nyou're connected with to the account.") + "\n\n")
	b.WriteString(st.Dim.Render("account  ") + st.Bold.Render(m.recover.username.Value()+"@"+domain) + "\n\n")
	b.WriteString(st.FieldLabelOn.Render("recovery code") + "\n")
	m.recover.code.SetWidth(inner)
	b.WriteString(m.recover.code.View() + "\n")
	b.WriteString(m.recoverStatusView(inner, "recovering account…"))
	if !tiny {
		b.WriteString(st.Faint.Render("format XXXX-XXXX-XXXX · pasting works") + "\n\n")
	}
	b.WriteString(st.ModalHint.Render("enter recover · esc back"))
	return b.String()
}

func (m Model) recoverDoneView(inner int, tiny bool) string {
	st := m.styles
	acct := m.recover.account
	domain := m.recoverDomainOr()
	if i := strings.Index(acct.Email, "@"); i >= 0 {
		domain = acct.Email[i+1:]
	}
	cmd := "ssh " + acct.Username + "@" + domain + " -p " + m.sshPort()

	var b strings.Builder
	b.WriteString(st.GreenText.Bold(true).Render("✓ Account recovered") + "\n\n")
	b.WriteString(st.Bold.Render(acct.Email) + "\n\n")
	b.WriteString(st.CommandBox.Width(inner).Render("$ "+st.IndigoText.Render(cmd)) + "\n\n")
	if tiny {
		b.WriteString(st.Dim.Render("generate fresh codes with :recovery once you're in") + "\n\n")
	} else {
		b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("ssh key added · "+m.recover.keyType) + "\n")
		b.WriteString("  " + st.Dim.Render(m.recover.keyFP) + "\n\n")
		b.WriteString(st.WarnBox.Width(inner).Render(
			st.WarnText.Render("That recovery code is now used.")+" "+
				st.Dim.Render("Once you're in, run :recovery to generate fresh codes and :keys to manage your keys.")) + "\n\n")
	}
	b.WriteString(st.ModalHint.Render("enter finish · r start over"))
	return b.String()
}
