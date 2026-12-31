package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	regStepInvite = iota
	regStepUsername
	regStepDone
)

var (
	inviteRe   = regexp.MustCompile(`^SH-[A-Z2-9]{4}-[A-Z2-9]{4}$`)
	usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,29}$`)
)

var takenUsernames = map[string]bool{
	"oliver": true, "admin": true, "maya": true, "register": true,
	"test": true, "postmaster": true, "root": true, "mail": true,
	"support": true, "abuse": true, "www": true, "api": true, "noreply": true,
}

type registerCheckedMsg struct {
	kind     string // "invite" or "username"
	username string
}

type registerState struct {
	step     int
	invite   textinput.Model
	username textinput.Model
	err      string
	code     string
	account  Account
}

// NewRegisterState builds the wizard inputs with the given styles.
func NewRegisterState(st Styles) registerState {
	inv := newInput(st, "SH-XXXX-XXXX", 14)
	usr := newInput(st, "yourname", 30)
	return registerState{step: regStepInvite, invite: inv, username: usr}
}

// StartRegister switches to the register wizard at the invite step.
func (m *Model) StartRegister() tea.Cmd {
	m.reg = NewRegisterState(m.styles)
	m.screen = screenRegister
	m.modal = modalNone
	m.busy = false
	m.busyWhat = ""
	return m.reg.invite.Focus()
}

func (m Model) handleRegisterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.busy {
		return m, nil
	}

	switch m.reg.step {
	case regStepInvite:
		switch k {
		case "enter":
			return m.submitInvite()
		}
		var cmd tea.Cmd
		m.reg.invite, cmd = m.reg.invite.Update(msg)
		m.reg.err = ""
		return m, cmd

	case regStepUsername:
		switch k {
		case "esc":
			m.reg.step = regStepInvite
			m.reg.err = ""
			m.reg.username.Blur()
			return m, m.reg.invite.Focus()
		case "enter":
			return m.submitUsername()
		}
		var cmd tea.Cmd
		m.reg.username, cmd = m.reg.username.Update(msg)
		m.reg.err = ""
		return m, cmd

	case regStepDone:
		switch k {
		case "enter":
			return m.finishRegister()
		case "r":
			m.reg = NewRegisterState(m.styles)
			return m, m.reg.invite.Focus()
		case "esc":
			m.reg.step = regStepUsername
			m.reg.err = ""
			return m, m.reg.username.Focus()
		}
	}
	return m, nil
}

func (m Model) submitInvite() (tea.Model, tea.Cmd) {
	code := strings.ToUpper(strings.TrimSpace(m.reg.invite.Value()))
	switch {
	case !inviteRe.MatchString(code):
		m.reg.err = "that doesn't look like an invite code — format is SH-XXXX-XXXX"
		return m, nil
	case code == "SH-EXPD-2345":
		m.reg.err = "that code expired — invite codes are only good for 15 minutes"
		return m, nil
	case code == "SH-USED-6789":
		m.reg.err = "that code has already been used — each invite works once"
		return m, nil
	}
	m.reg.code = code
	m.reg.err = ""
	m.reg.invite.SetValue(code)
	m.busy = true
	m.busyWhat = "invite"
	done := tea.Tick(550*time.Millisecond, func(time.Time) tea.Msg {
		return registerCheckedMsg{kind: "invite"}
	})
	return m, tea.Batch(m.spinner.Tick, done)
}

func (m Model) submitUsername() (tea.Model, tea.Cmd) {
	uname := strings.ToLower(strings.TrimSpace(m.reg.username.Value()))
	switch {
	case !usernameRe.MatchString(uname):
		m.reg.err = "3–30 chars: letters, numbers, . _ - (start with a letter or number)"
		return m, nil
	case takenUsernames[uname]:
		m.reg.err = "that username is taken — try another"
		return m, nil
	}
	m.reg.username.SetValue(uname)
	m.reg.err = ""
	m.busy = true
	m.busyWhat = "username"
	done := tea.Tick(650*time.Millisecond, func(time.Time) tea.Msg {
		return registerCheckedMsg{kind: "username", username: uname}
	})
	return m, tea.Batch(m.spinner.Tick, done)
}

func (m *Model) finishRegisterCheck(msg registerCheckedMsg) tea.Cmd {
	m.busy = false
	m.busyWhat = ""
	m.reg.err = ""
	switch msg.kind {
	case "invite":
		m.reg.step = regStepUsername
		m.reg.username.SetValue("")
		return m.reg.username.Focus()
	case "username":
		m.reg.step = regStepDone
		m.reg.account = Account{Username: msg.username, Email: msg.username + "@" + Domain}
	}
	return nil
}

func (m Model) finishRegister() (tea.Model, tea.Cmd) {
	m.screen = screenInbox
	m.account = m.reg.account
	m.focus = focusList
	m.selected = 0
	m.query = ""
	m.modal = modalNone
	m.busy = false
	m.previewFor = ""
	m.refreshPreview()
	m.toastNow("Welcome to shmail, "+m.account.Username, false)
	return m, m.toastCmd()
}

func usernameStatus(uname string) (string, int) {
	uname = strings.ToLower(strings.TrimSpace(uname))
	if uname == "" {
		return "", 0
	}
	if !usernameRe.MatchString(uname) {
		return "3–30 chars · lowercase letters, numbers, . _ -", 3
	}
	if takenUsernames[uname] {
		return "already taken", 2
	}
	return "✓ available", 1
}

// ---------- register view ----------

func (m Model) registerView() string {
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
	steps := m.registerStepsView(inner)

	var content string
	for level := 0; level < 3; level++ {
		tiny := level >= 2
		var card string
		switch m.reg.step {
		case regStepInvite:
			card = m.registerInviteView(inner, tiny)
		case regStepUsername:
			card = m.registerUsernameView(inner, tiny)
		default:
			card = m.registerDoneView(inner, tiny)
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

func (m Model) registerStepsView(width int) string {
	st := m.styles
	labels := []string{"invite", "username", "done"}
	parts := make([]string, 0, len(labels)*2-1)
	for i, l := range labels {
		label := fmt.Sprintf("%d %s", i+1, l)
		switch {
		case i == m.reg.step:
			parts = append(parts, st.FuchsiaText.Bold(true).Render("● "+label))
		case i < m.reg.step:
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

func (m Model) registerInviteView(inner int, tiny bool) string {
	st := m.styles
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("You're invited") + "\n")
	b.WriteString(st.Dim.Render("Enter a single-use invite code. The owner mints codes in their\nTUI and each one expires after 15 minutes.") + "\n\n")

	b.WriteString(st.FieldLabelOn.Render("invite code") + "\n")
	m.reg.invite.SetWidth(inner)
	b.WriteString(m.reg.invite.View() + "\n\n")

	if m.busy && m.busyWhat == "invite" {
		b.WriteString(st.Spinner.Render(m.spinner.View()) + " " + st.Dim.Render("checking invite…") + "\n\n")
	} else if m.reg.err != "" {
		b.WriteString(st.ErrorText.Render("! "+m.reg.err) + "\n\n")
	}

	if !tiny {
		b.WriteString(st.Faint.Render("lab codes: SH-7K2Q-9FMA valid · SH-EXPD-2345 expired ·\nSH-USED-6789 used") + "\n\n")
	}
	b.WriteString(st.ModalHint.Render("enter verify · ctrl+c quit"))
	return b.String()
}

func (m Model) registerUsernameView(inner int, tiny bool) string {
	st := m.styles
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Pick a username") + "\n")
	b.WriteString(st.Dim.Render("Your address will be <username>@shmail.vaultless.dev.\nIt can't be changed later.") + "\n\n")

	b.WriteString(st.FieldLabelOn.Render("username") + "\n")
	suffix := "@" + Domain
	suffixW := ansiWidth(suffix) + 4
	inputW := inner - suffixW
	if inputW < 10 {
		inputW = 10
	}
	m.reg.username.SetWidth(inputW)
	line := m.reg.username.View() + " " + st.Faint.Render(suffix)
	b.WriteString(ansiTruncate(line, inner) + "\n")

	if text, kind := usernameStatus(m.reg.username.Value()); text != "" && !(m.busy && m.busyWhat == "username") {
		switch kind {
		case 1:
			b.WriteString(st.GreenText.Render(text))
		case 2:
			b.WriteString(st.RedText.Render(text))
		default:
			b.WriteString(st.Faint.Render(text))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")

	if m.busy && m.busyWhat == "username" {
		b.WriteString(st.Spinner.Render(m.spinner.View()) + " " + st.Dim.Render("checking username…") + "\n\n")
	} else if m.reg.err != "" {
		b.WriteString(st.ErrorText.Render("! "+m.reg.err) + "\n\n")
	}

	if !tiny {
		b.WriteString(st.Faint.Render("taken in lab: oliver, admin, maya, register, test") + "\n\n")
	}
	b.WriteString(st.ModalHint.Render("enter create account · esc back"))
	return b.String()
}

func (m Model) registerDoneView(inner int, tiny bool) string {
	st := m.styles
	acct := m.reg.account
	var b strings.Builder
	b.WriteString(st.GreenText.Bold(true).Render("✓ Account created") + "\n\n")
	b.WriteString(st.Bold.Render(acct.Email) + "\n\n")

	cmd := "ssh " + acct.Username + "@" + Domain + " -p " + SSHPort
	b.WriteString(st.CommandBox.Width(inner).Render("$ "+st.IndigoText.Render(cmd)) + "\n\n")

	if tiny {
		b.WriteString(st.Dim.Render("backup key: :keys add once you're in") + "\n\n")
	} else {
		b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("ssh key added · "+KeyType+" "+KeyFP) + "\n")
		b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("invite "+m.reg.code+" used") + "\n\n")

		warn := st.WarnBox.Width(inner).Render(
			st.WarnText.Render("No recovery codes yet.") + " " +
				st.Dim.Render("Add a backup key with :keys add once you're in, so a lost laptop doesn't lock you out."))
		b.WriteString(warn + "\n\n")
	}
	b.WriteString(st.ModalHint.Render("enter open inbox · r start over · esc back"))
	return b.String()
}

func ansiWidth(s string) int { return ansi.StringWidth(s) }

func ansiTruncate(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}
