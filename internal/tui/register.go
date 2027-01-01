package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sectersion/shmail/internal/mail"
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
	"recover": true, "test": true, "postmaster": true, "root": true, "mail": true,
	"support": true, "abuse": true, "www": true, "api": true, "noreply": true,
}

type registerCheckedMsg struct {
	kind     string // "invite" or "username"
	username string
	err      error
}

type registerDoneMsg struct {
	account  Account
	username string
	err      error
}

// RegisterBackend is the real registration service behind the wizard. When a
// Model has one, the wizard validates and creates accounts through it instead
// of the lab's fake in-memory checks.
type RegisterBackend interface {
	// CheckInvite reports whether code can be redeemed. An empty code is the
	// owner bootstrap on an empty server.
	CheckInvite(code string) error
	// CheckUsername reports whether username can be claimed with code.
	CheckUsername(code, username string) error
	// Register atomically creates the account, consumes the invite, and
	// enrolls the session's public key.
	Register(code, username string) (Account, error)
	// KeyInfo describes the public key offered for this SSH session, for the
	// confirmation screen.
	KeyInfo() (keyType, fingerprint string)
	// Domain is the mail domain accounts are created under.
	Domain() string
}

// NewRegisterSession builds a register-only model backed by a real backend.
// It shares the lab's wizard visuals and returns tea.Quit when the done screen
// is confirmed.
func NewRegisterSession(backend RegisterBackend) Model {
	m := NewLab()
	m.threads = nil
	m.account = Account{}
	m.regBackend = backend
	m.regDomain = backend.Domain()
	if p, ok := backend.(interface{ Port() string }); ok {
		m.sshPortValue = p.Port()
	}
	m.reg = NewRegisterState(m.styles)
	m.reg.keyType, m.reg.keyFP = backend.KeyInfo()
	m.screen = screenRegister
	m.initCmd = m.reg.invite.Focus()
	return m
}

func (m Model) live() bool { return m.regBackend != nil }

type registerState struct {
	step     int
	invite   textinput.Model
	username textinput.Model
	err      string
	code     string
	account  Account
	keyType  string
	keyFP    string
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
			return m, tea.Batch(m.reg.invite.Focus(), clearScreenCmd())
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
			return m, tea.Batch(m.reg.invite.Focus(), clearScreenCmd())
		case "esc":
			m.reg.step = regStepUsername
			m.reg.err = ""
			return m, tea.Batch(m.reg.username.Focus(), clearScreenCmd())
		}
	}
	return m, nil
}

func (m Model) submitInvite() (tea.Model, tea.Cmd) {
	code := strings.ToUpper(strings.TrimSpace(m.reg.invite.Value()))
	if m.live() {
		code = mail.NormalizeInviteCode(code)
		if code != "" {
			if err := mail.ValidateInviteCode(code); err != nil {
				m.reg.err = "that doesn't look like an invite code — format is SH-XXXX-XXXX"
				return m, nil
			}
		}
		m.reg.code = code
		m.reg.err = ""
		m.reg.invite.SetValue(code)
		m.busy = true
		m.busyWhat = "invite"
		backend := m.regBackend
		check := func() tea.Msg {
			return registerCheckedMsg{kind: "invite", err: backend.CheckInvite(code)}
		}
		return m, tea.Batch(m.spinner.Tick, check)
	}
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
	if m.live() {
		uname = mail.NormalizeUsername(uname)
		if err := mail.ValidateUsername(uname); err != nil {
			m.reg.err = friendlyUsernameErr(err)
			return m, nil
		}
		m.reg.username.SetValue(uname)
		m.reg.err = ""
		m.busy = true
		m.busyWhat = "username"
		backend, code := m.regBackend, m.reg.code
		check := func() tea.Msg {
			return registerCheckedMsg{kind: "username", username: uname, err: backend.CheckUsername(code, uname)}
		}
		return m, tea.Batch(m.spinner.Tick, check)
	}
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
	if m.live() {
		if msg.err != nil {
			m.reg.err = msg.err.Error()
			return nil
		}
		switch msg.kind {
		case "invite":
			m.reg.step = regStepUsername
			m.reg.username.SetValue("")
			return tea.Batch(m.reg.username.Focus(), clearScreenCmd())
		case "username":
			m.busy = true
			m.busyWhat = "create"
			backend, code := m.regBackend, m.reg.code
			uname := msg.username
			create := func() tea.Msg {
				acct, err := backend.Register(code, uname)
				return registerDoneMsg{account: acct, username: uname, err: err}
			}
			return tea.Batch(m.spinner.Tick, create)
		}
		return nil
	}
	switch msg.kind {
	case "invite":
		m.reg.step = regStepUsername
		m.reg.username.SetValue("")
		return tea.Batch(m.reg.username.Focus(), clearScreenCmd())
	case "username":
		m.reg.step = regStepDone
		m.reg.account = Account{Username: msg.username, Email: msg.username + "@" + Domain}
		return clearScreenCmd()
	}
	return nil
}

// clearScreenCmd forces a full repaint on the next frame. The register cards
// change height between steps, and the full-screen diff renderer can leave
// stale rows behind when lines shift vertically; clearing keeps every
// transition clean.
func clearScreenCmd() tea.Cmd {
	return func() tea.Msg { return tea.ClearScreen() }
}

func (m Model) finishRegisterDone(msg registerDoneMsg) Model {
	m.busy = false
	m.busyWhat = ""
	if msg.err != nil {
		m.reg.err = msg.err.Error()
		return m
	}
	m.reg.err = ""
	m.reg.step = regStepDone
	m.reg.account = msg.account
	return m
}

func friendlyUsernameErr(err error) string {
	switch {
	case errors.Is(err, mail.ErrUsernameReserved):
		return "that username is reserved — pick another"
	case errors.Is(err, mail.ErrUsernameInvalid):
		return "3–30 chars: letters, numbers, . _ - (start with a letter or number)"
	default:
		return err.Error()
	}
}

func (m Model) finishRegister() (tea.Model, tea.Cmd) {
	if m.live() {
		return m, tea.Quit
	}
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
	return m, tea.Batch(m.toastCmd(), clearScreenCmd())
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

// registerStatusView renders the fixed two-line status slot shared by the
// invite and username steps: a spinner, an error, or blank lines. Keeping the
// slot height constant means busy/error changes never move the card.
func (m Model) registerStatusView(inner int, busyLabel string) string {
	st := m.styles
	var lines []string
	switch {
	case m.busy && m.busyWhat != "":
		lines = []string{st.Spinner.Render(m.spinner.View()) + " " + st.Dim.Render(busyLabel)}
	case m.reg.err != "":
		lines = strings.Split(st.ErrorText.Width(inner).Render("! "+m.reg.err), "\n")
	}
	for len(lines) < 2 {
		lines = append(lines, "")
	}
	if len(lines) > 2 {
		lines = lines[:2]
		lines[1] = ansi.Truncate(lines[1], inner, "…")
	}
	return strings.Join(lines, "\n") + "\n"
}

func (m Model) registerInviteView(inner int, tiny bool) string {
	st := m.styles
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("You're invited") + "\n")
	b.WriteString(st.Dim.Render("Enter a single-use invite code. The owner mints codes in their\nTUI and each one expires after 15 minutes.") + "\n\n")

	b.WriteString(st.FieldLabelOn.Render("invite code") + "\n")
	m.reg.invite.SetWidth(inner)
	b.WriteString(m.reg.invite.View() + "\n")

	b.WriteString(m.registerStatusView(inner, "checking invite…"))

	if !tiny {
		if m.live() {
			b.WriteString(st.Faint.Render("no code? on a fresh server the owner can register first\nby leaving this blank.") + "\n\n")
		} else {
			b.WriteString(st.Faint.Render("lab codes: SH-7K2Q-9FMA valid · SH-EXPD-2345 expired ·\nSH-USED-6789 used") + "\n\n")
		}
	}
	b.WriteString(st.ModalHint.Render("enter verify · ctrl+c quit"))
	return b.String()
}

func (m Model) registerUsernameView(inner int, tiny bool) string {
	st := m.styles
	domain := Domain
	if m.regDomain != "" {
		domain = m.regDomain
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Pick a username") + "\n")
	b.WriteString(st.Dim.Render("Your address will be <username>@"+domain+".\nIt can't be changed later.") + "\n\n")

	b.WriteString(st.FieldLabelOn.Render("username") + "\n")
	suffix := "@" + domain
	suffixW := ansiWidth(suffix) + 4
	inputW := inner - suffixW
	if inputW < 10 {
		inputW = 10
	}
	m.reg.username.SetWidth(inputW)
	line := m.reg.username.View() + " " + st.Faint.Render(suffix)
	b.WriteString(ansiTruncate(line, inner) + "\n")

	var statusText string
	var statusKind int
	if m.live() {
		statusText, statusKind = liveUsernameStatus(m.reg.username.Value())
	} else {
		statusText, statusKind = usernameStatus(m.reg.username.Value())
	}
	if statusText != "" && !m.busy {
		switch statusKind {
		case 1:
			b.WriteString(st.GreenText.Render(statusText))
		case 2:
			b.WriteString(st.RedText.Render(statusText))
		default:
			b.WriteString(st.Faint.Render(statusText))
		}
	}
	// The status line is always present so the card height stays fixed while
	// the username is typed.
	b.WriteString("\n")

	busyLabel := "checking username…"
	if m.busyWhat == "create" {
		busyLabel = "creating account…"
	}
	b.WriteString(m.registerStatusView(inner, busyLabel))

	if !tiny {
		if m.live() {
			b.WriteString(st.Faint.Render("3–30 chars · a-z, 0-9, . _ - · some names are reserved") + "\n\n")
		} else {
			b.WriteString(st.Faint.Render("taken in lab: oliver, admin, maya, register, test") + "\n\n")
		}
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

	domain := Domain
	if i := strings.Index(acct.Email, "@"); i >= 0 {
		domain = acct.Email[i+1:]
	}
	cmd := "ssh " + acct.Username + "@" + domain + " -p " + m.sshPort()
	b.WriteString(st.CommandBox.Width(inner).Render("$ "+st.IndigoText.Render(cmd)) + "\n\n")

	keyType, keyFP := KeyType, KeyFP
	if m.live() {
		keyType, keyFP = m.reg.keyType, m.reg.keyFP
	}

	if tiny {
		b.WriteString(st.Dim.Render("backup key: :keys add once you're in") + "\n\n")
	} else {
		if m.live() {
			b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("ssh key added · "+keyType) + "\n")
			b.WriteString("  " + st.Dim.Render(keyFP) + "\n")
		} else {
			b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("ssh key added · "+keyType+" "+keyFP) + "\n")
		}
		if m.reg.code != "" {
			b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("invite "+m.reg.code+" used") + "\n\n")
		} else {
			b.WriteString(st.GreenText.Render("✓") + " " + st.Dim.Render("owner account created") + "\n\n")
		}

		warn := st.WarnBox.Width(inner).Render(
			st.WarnText.Render("No recovery codes yet.") + " " +
				st.Dim.Render("Add a backup key with :keys add, or generate one-time codes with :recovery once you're in."))
		b.WriteString(warn + "\n\n")
	}
	hint := "enter open inbox · r start over · esc back"
	if m.live() {
		hint = "enter finish · r start over · esc back"
	}
	b.WriteString(st.ModalHint.Render(hint))
	return b.String()
}

func liveUsernameStatus(uname string) (string, int) {
	uname = mail.NormalizeUsername(uname)
	if uname == "" {
		return "", 0
	}
	err := mail.ValidateUsername(uname)
	switch {
	case err == nil:
		return "", 0
	case errors.Is(err, mail.ErrUsernameReserved):
		return "reserved", 2
	default:
		return "3–30 chars · lowercase letters, numbers, . _ -", 3
	}
}

func ansiWidth(s string) int { return ansi.StringWidth(s) }

func ansiTruncate(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}
