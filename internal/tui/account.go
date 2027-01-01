package tui

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sectersion/shmail/internal/mail"
)

// ---------- paste helpers ----------

// pasteInviteCode cleans a pasted invite code: whitespace/newlines and
// missing dashes are normalized into SH-XXXX-XXXX.
func pasteInviteCode(s string) string {
	cleaned := strings.ToUpper(strings.Join(strings.Fields(s), ""))
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	if len(cleaned) == 10 && strings.HasPrefix(cleaned, "SH") {
		return "SH-" + cleaned[2:6] + "-" + cleaned[6:10]
	}
	return mail.NormalizeInviteCode(s)
}

// pasteUsername cleans a pasted username or full address into its local part.
func pasteUsername(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(s, "@"); i >= 0 {
		s = s[:i]
	}
	return strings.Join(strings.Fields(s), "")
}

// pasteKeyLine reduces a pasted authorized-key blob to its first non-empty
// line. A pasted private key still reaches the backend, which rejects it with
// a clear message.
func pasteKeyLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// pasteRecoveryCode cleans a pasted recovery code into XXXX-XXXX-XXXX.
func pasteRecoveryCode(s string) string {
	return mail.NormalizeRecoveryCode(s)
}

// pasteSingleLine flattens pasted line breaks and tabs into spaces for
// single-line profile fields.
func pasteSingleLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return s
}

// handlePaste routes bracketed-paste text to whichever input is active,
// sanitizing codes, usernames, and key lines before they land in the field.
func (m Model) handlePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenChat:
		var cmd tea.Cmd
		m.chat.input, cmd = m.chat.input.Update(tea.PasteMsg{Content: pasteSingleLine(msg.Content)})
		m.chat.err = ""
		return m, cmd
	case screenRegister:
		if m.busy {
			return m, nil
		}
		var cmd tea.Cmd
		switch m.reg.step {
		case regStepInvite:
			m.reg.invite, cmd = m.reg.invite.Update(tea.PasteMsg{Content: pasteInviteCode(msg.Content)})
		case regStepUsername:
			m.reg.username, cmd = m.reg.username.Update(tea.PasteMsg{Content: pasteUsername(msg.Content)})
		default:
			return m, nil
		}
		m.reg.err = ""
		return m, tea.Batch(cmd, clearScreenCmd())
	case screenRecover:
		return m.handleRecoverPaste(msg)
	}

	switch m.modal {
	case modalKeyAdd:
		if m.keyBusy {
			return m, nil
		}
		var cmd tea.Cmd
		m.keyInput, cmd = m.keyInput.Update(tea.PasteMsg{Content: pasteKeyLine(msg.Content)})
		m.keyErr = ""
		return m, cmd
	case modalCommand:
		var cmd tea.Cmd
		m.cmdInput, cmd = m.cmdInput.Update(msg)
		m.cmdError = ""
		return m, cmd
	case modalSettings:
		if m.settingsBusy {
			return m, nil
		}
		var cmd tea.Cmd
		pasted := pasteSingleLine(msg.Content)
		switch m.settingsFocus {
		case 0:
			m.settingsName, cmd = m.settingsName.Update(tea.PasteMsg{Content: pasted})
		case 1:
			m.settingsSig, cmd = m.settingsSig.Update(tea.PasteMsg{Content: pasted})
		case 2:
			m.settingsTZ, cmd = m.settingsTZ.Update(tea.PasteMsg{Content: pasted})
		case 3:
			m.settingsTheme, cmd = m.settingsTheme.Update(tea.PasteMsg{Content: pasted})
		default:
			m.settingsNotify, cmd = m.settingsNotify.Update(tea.PasteMsg{Content: pasted})
		}
		m.settingsErr = ""
		return m, cmd
	case modalDeleteAccount:
		if m.deleteBusy {
			return m, nil
		}
		var cmd tea.Cmd
		m.deleteInput, cmd = m.deleteInput.Update(tea.PasteMsg{Content: pasteUsername(msg.Content)})
		m.deleteErr = ""
		return m, cmd
	case modalCompose:
		return m.updateComposePaste(msg)
	}

	if m.searching {
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		m.query = m.searchInput.Value()
		m.selected = 0
		m.clampSelection()
		m.refreshPreview()
		if m.liveInbox() {
			return m, tea.Batch(cmd, m.loadThreadsCmd(m.query))
		}
		return m, cmd
	}
	return m, nil
}

func (m Model) updateComposePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	cs := &m.compose
	if cs.sending {
		return m, nil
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
	if m.liveInbox() && composeHasContent(*cs) {
		m.draftSeq++
		return m, tea.Batch(cmd, draftTickCmd(m.draftSeq))
	}
	return m, cmd
}

// ---------- :keys subcommands ----------

func (m Model) keyCommandError(text string) (tea.Model, tea.Cmd) {
	m.cmdError = text
	m.modal = modalCommand
	return m, m.cmdInput.Focus()
}

func (m Model) runKeysCommand(fields []string) (tea.Model, tea.Cmd) {
	sub := strings.ToLower(fields[1])
	switch sub {
	case "add":
		return m.openKeyAdd()
	case "remove":
		if len(fields) < 3 {
			return m.keyCommandError("usage: :keys remove <n> — run :keys to see key numbers")
		}
		n, err := strconv.Atoi(fields[2])
		if err != nil || n < 1 {
			return m.keyCommandError("usage: :keys remove <n> — n is the number shown by :keys")
		}
		if n > len(m.sshKeys) {
			return m.keyCommandError(fmt.Sprintf("no key %d — run :keys to see key numbers", n))
		}
		key := m.sshKeys[n-1]
		label := key.Label
		if label == "" {
			label = fmt.Sprintf("key %d", n)
		}
		if !m.liveInbox() {
			if len(m.sshKeys) <= 1 {
				return m.keyCommandError("you can't remove the last key on your account — add another key first")
			}
			m.sshKeys = append(m.sshKeys[:n-1], m.sshKeys[n:]...)
			m.modal = modalKeys
			m.toastNow("Removed "+label, false)
			return m, m.toastCmd()
		}
		m.modal = modalKeys
		return m, m.removeKeyCmd(key.ID, label)
	case "label":
		if len(fields) < 4 {
			return m.keyCommandError("usage: :keys label <n> <name> — n is the number shown by :keys")
		}
		n, err := strconv.Atoi(fields[2])
		if err != nil || n < 1 {
			return m.keyCommandError("usage: :keys label <n> <name> — n is the number shown by :keys")
		}
		if n > len(m.sshKeys) {
			return m.keyCommandError(fmt.Sprintf("no key %d — run :keys to see key numbers", n))
		}
		label := strings.TrimSpace(strings.Join(fields[3:], " "))
		if len([]rune(label)) > 40 {
			return m.keyCommandError("key label is too long — keep it to 40 characters")
		}
		if label == "" {
			return m.keyCommandError("usage: :keys label <n> <name>")
		}
		key := m.sshKeys[n-1]
		if !m.liveInbox() {
			m.sshKeys[n-1].Label = label
			m.modal = modalKeys
			m.toastNow("Renamed key to "+label, false)
			return m, m.toastCmd()
		}
		m.modal = modalKeys
		return m, m.renameKeyCmd(key.ID, label)
	default:
		return m.keyCommandError("usage: :keys · :keys add · :keys remove <n> · :keys label <n> <name>")
	}
}

// ---------- add-key modal ----------

func (m Model) openKeyAdd() (tea.Model, tea.Cmd) {
	m.modal = modalKeyAdd
	m.keyErr = ""
	m.keyBusy = false
	m.keyInput.SetValue("")
	return m, m.keyInput.Focus()
}

func (m Model) updateKeyAddKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.keyBusy {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		m.keyInput.Blur()
		m.keyErr = ""
		return m, nil
	case "enter":
		return m.submitKeyAdd()
	}
	var cmd tea.Cmd
	m.keyInput, cmd = m.keyInput.Update(msg)
	m.keyErr = ""
	return m, cmd
}

func (m Model) submitKeyAdd() (tea.Model, tea.Cmd) {
	line := pasteKeyLine(m.keyInput.Value())
	if line == "" {
		m.keyErr = "paste an SSH public key first"
		return m, nil
	}
	if m.liveInbox() {
		m.keyBusy = true
		m.keyErr = ""
		return m, m.addKeyCmd(line)
	}
	fields := strings.Fields(line)
	typ := ""
	if len(fields) > 0 {
		typ = fields[0]
	}
	if len(fields) < 2 || !strings.Contains(typ, "ssh-") && !strings.HasPrefix(typ, "ecdsa-") && !strings.HasPrefix(typ, "sk-") {
		m.keyErr = "that doesn't look like an SSH public key — paste the line from your .pub file"
		return m, nil
	}
	label := "added key"
	if len(fields) > 2 {
		label = strings.Join(fields[2:], " ")
	}
	key := SSHKeyInfo{
		ID:          fmt.Sprintf("lab-%d", len(m.sshKeys)+1),
		Label:       label,
		Type:        labKeyType(typ),
		Fingerprint: fmt.Sprintf("SHA256:lab%d", len(m.sshKeys)+1),
		Added:       time.Now(),
	}
	m.sshKeys = append(m.sshKeys, key)
	m.modal = modalNone
	m.keyInput.Blur()
	m.keyInput.SetValue("")
	m.keyErr = ""
	m.toastNow("Key added · "+key.Fingerprint, false)
	return m, m.toastCmd()
}

func (m Model) addKeyCmd(line string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		k, err := backend.AddKey(line)
		return keyAddedMsg{key: k, err: err}
	}
}

func (m Model) removeKeyCmd(id, label string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return keyRemovedMsg{label: label, err: backend.RemoveKey(id)}
	}
}

func (m Model) renameKeyCmd(id, label string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return keyRenamedMsg{label: label, err: backend.RenameKey(id, label)}
	}
}

func (m Model) generateRecoveryCodesCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		codes, err := backend.GenerateRecoveryCodes()
		return recoveryCodesMsg{codes: codes, err: err}
	}
}

func (m Model) mintRecoveryForCmd(username string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		code, err := backend.MintRecoveryFor(username)
		return recoveryMintedMsg{username: username, code: code, err: err}
	}
}

func (m Model) loadUsersCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		users, err := backend.ListUsers()
		return usersLoadedMsg{users: users, err: err}
	}
}

func (m Model) finishKeyAdded(msg keyAddedMsg) (tea.Model, tea.Cmd) {
	m.keyBusy = false
	if msg.err != nil {
		m.keyErr = msg.err.Error()
		return m, nil
	}
	m.modal = modalNone
	m.keyInput.Blur()
	m.keyInput.SetValue("")
	m.keyErr = ""
	m.toastNow("Key added · "+msg.key.Fingerprint, false)
	return m, tea.Batch(m.loadKeysCmd(), m.toastCmd())
}

func (m Model) finishKeyRemoved(msg keyRemovedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	m.toastNow("Removed "+msg.label, false)
	return m, tea.Batch(m.loadKeysCmd(), m.toastCmd())
}

func (m Model) finishKeyRenamed(msg keyRenamedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	m.toastNow("Renamed key to "+msg.label, false)
	return m, tea.Batch(m.loadKeysCmd(), m.toastCmd())
}

func (m Model) finishRecoveryCodes(msg recoveryCodesMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	m.recoveryCodes = msg.codes
	m.recoveryFor = ""
	m.recoveryCount = len(msg.codes)
	m.modal = modalRecovery
	return m, nil
}

func (m Model) finishRecoveryMinted(msg recoveryMintedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow(msg.err.Error(), true)
		return m, m.toastCmd()
	}
	m.recoveryCodes = []string{msg.code}
	m.recoveryFor = msg.username
	m.modal = modalRecovery
	return m, nil
}

func (m Model) finishUsersLoaded(msg usersLoadedMsg) (tea.Model, tea.Cmd) {
	m.usersLoaded = true
	if msg.err != nil {
		m.usersErr = msg.err.Error()
		return m, nil
	}
	m.usersErr = ""
	m.users = msg.users
	return m, nil
}

// ---------- account settings ----------

func (m Model) location() *time.Location {
	if tz := strings.TrimSpace(m.account.Timezone); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.Local
}

func (m *Model) setSettingsFocus(focus int) tea.Cmd {
	m.settingsFocus = focus
	m.settingsName.Blur()
	m.settingsSig.Blur()
	m.settingsTZ.Blur()
	m.settingsTheme.Blur()
	m.settingsNotify.Blur()
	m.settingsDirectory.Blur()
	switch focus {
	case 0:
		return m.settingsName.Focus()
	case 1:
		return m.settingsSig.Focus()
	case 2:
		return m.settingsTZ.Focus()
	case 3:
		return m.settingsTheme.Focus()
	case 4:
		return m.settingsNotify.Focus()
	default:
		return m.settingsDirectory.Focus()
	}
}

func (m Model) openSettings() (tea.Model, tea.Cmd) {
	m.modal = modalSettings
	m.settingsErr = ""
	m.settingsBusy = false
	m.settingsName.SetValue("")
	m.settingsSig.SetValue("")
	m.settingsTZ.SetValue("")
	m.settingsTheme.SetValue("")
	m.settingsNotify.SetValue("on")
	if m.account.NotificationsOff {
		m.settingsNotify.SetValue("off")
	}
	m.settingsDirectory.SetValue("on")
	if m.account.DirectoryHidden {
		m.settingsDirectory.SetValue("off")
	}
	focusCmd := m.setSettingsFocus(0)
	if m.liveInbox() {
		return m, tea.Batch(focusCmd, m.loadSettingsCmd())
	}
	m.settingsName.SetValue("Oliver Bigbee")
	m.settingsSig.SetValue("Sent from shmail — ssh shmail.vaultless.dev")
	m.settingsTZ.SetValue("America/Chicago")
	m.settingsTheme.SetValue("auto")
	m.settingsNotify.SetValue("on")
	m.settingsDirectory.SetValue("on")
	return m, focusCmd
}

func (m Model) updateSettingsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.settingsBusy {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		m.settingsName.Blur()
		m.settingsSig.Blur()
		m.settingsTZ.Blur()
		m.settingsTheme.Blur()
		m.settingsNotify.Blur()
		m.settingsDirectory.Blur()
		m.settingsErr = ""
		return m, nil
	case "tab":
		return m, m.setSettingsFocus((m.settingsFocus + 1) % 6)
	case "shift+tab":
		return m, m.setSettingsFocus((m.settingsFocus + 5) % 6)
	case "enter":
		return m.submitSettings()
	}
	var cmd tea.Cmd
	switch m.settingsFocus {
	case 0:
		m.settingsName, cmd = m.settingsName.Update(msg)
	case 1:
		m.settingsSig, cmd = m.settingsSig.Update(msg)
	case 2:
		m.settingsTZ, cmd = m.settingsTZ.Update(msg)
	case 3:
		m.settingsTheme, cmd = m.settingsTheme.Update(msg)
	case 4:
		m.settingsNotify, cmd = m.settingsNotify.Update(msg)
	default:
		m.settingsDirectory, cmd = m.settingsDirectory.Update(msg)
	}
	m.settingsErr = ""
	return m, cmd
}

func (m Model) submitSettings() (tea.Model, tea.Cmd) {
	info := SettingsInfo{
		DisplayName: strings.TrimSpace(m.settingsName.Value()),
		Signature:   strings.TrimSpace(m.settingsSig.Value()),
		Timezone:    strings.TrimSpace(m.settingsTZ.Value()),
		Theme:       strings.ToLower(strings.TrimSpace(m.settingsTheme.Value())),
	}
	if info.Theme == "" {
		info.Theme = "auto"
	}
	switch strings.ToLower(strings.TrimSpace(m.settingsNotify.Value())) {
	case "", "on", "true", "yes", "1":
	case "off", "false", "no", "0":
		info.NotificationsOff = true
	default:
		m.settingsErr = "notifications must be on or off"
		return m, nil
	}
	switch strings.ToLower(strings.TrimSpace(m.settingsDirectory.Value())) {
	case "", "on", "true", "yes", "1", "visible":
	case "off", "false", "no", "0", "hidden":
		info.DirectoryHidden = true
	default:
		m.settingsErr = "public directory must be on or off"
		return m, nil
	}
	if !m.liveInbox() {
		m.modal = modalNone
		m.settingsName.Blur()
		m.settingsSig.Blur()
		m.settingsTZ.Blur()
		m.settingsTheme.Blur()
		m.settingsNotify.Blur()
		m.settingsDirectory.Blur()
		m.settingsErr = ""
		m.account.Timezone = info.Timezone
		m.account.Theme = info.Theme
		m.account.NotificationsOff = info.NotificationsOff
		m.account.DirectoryHidden = info.DirectoryHidden
		if info.NotificationsOff {
			m.mailNotifyInit = false
			m.mailUnreadTotal = 0
		}
		switch info.Theme {
		case "light":
			m.applyPalette(false)
		case "dark":
			m.applyPalette(true)
		}
		m.toastNow("Settings saved", false)
		return m, m.toastCmd()
	}
	m.settingsBusy = true
	m.settingsErr = ""
	return m, m.saveSettingsCmd(info)
}

func (m Model) loadSettingsCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		info, err := backend.Settings()
		return settingsLoadedMsg{settings: info, err: err}
	}
}

func (m Model) saveSettingsCmd(info SettingsInfo) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return settingsSavedMsg{settings: info, err: backend.SaveSettings(info)}
	}
}

func (m Model) finishSettingsLoaded(msg settingsLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		if m.modal == modalSettings {
			m.settingsErr = "couldn't load account settings — try again"
		}
		return m, nil
	}
	if m.modal == modalSettings {
		m.settingsName.SetValue(msg.settings.DisplayName)
		m.settingsSig.SetValue(msg.settings.Signature)
		m.settingsTZ.SetValue(msg.settings.Timezone)
		m.settingsTheme.SetValue(msg.settings.Theme)
		if msg.settings.NotificationsOff {
			m.settingsNotify.SetValue("off")
		} else {
			m.settingsNotify.SetValue("on")
		}
		if msg.settings.DirectoryHidden {
			m.settingsDirectory.SetValue("off")
		} else {
			m.settingsDirectory.SetValue("on")
		}
		m.settingsErr = ""
	}
	return m, nil
}

func (m Model) finishSettingsSaved(msg settingsSavedMsg) (tea.Model, tea.Cmd) {
	m.settingsBusy = false
	if msg.err != nil {
		m.settingsErr = msg.err.Error()
		return m, nil
	}
	m.modal = modalNone
	m.settingsName.Blur()
	m.settingsSig.Blur()
	m.settingsTZ.Blur()
	m.settingsTheme.Blur()
	m.settingsNotify.Blur()
	m.settingsDirectory.Blur()
	m.settingsErr = ""
	m.account.Timezone = msg.settings.Timezone
	m.account.Theme = msg.settings.Theme
	m.account.NotificationsOff = msg.settings.NotificationsOff
	m.account.DirectoryHidden = msg.settings.DirectoryHidden
	if m.account.NotificationsOff {
		m.mailNotifyInit = false
		m.mailUnreadTotal = 0
	}
	cmd := m.toastCmd()
	switch strings.ToLower(strings.TrimSpace(msg.settings.Theme)) {
	case "light":
		m.applyPalette(false)
	case "dark":
		m.applyPalette(true)
	default:
		cmd = tea.Batch(cmd, tea.RequestBackgroundColor)
	}
	m.toastNow("Settings saved", false)
	return m, cmd
}

func (m Model) settingsModalView() string {
	st := m.styles
	w := 74
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	name := strings.TrimSpace(m.settingsName.Value())
	if name == "" {
		name = m.account.Username
	}
	preview := mail.FormatAddress(name, m.account.Email)

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Account settings"))
	b.WriteString("  " + st.Dim.Render("· "+m.account.Email) + "\n\n")
	b.WriteString(st.Dim.Render("Signature follows --; timezone is IANA; theme is auto, dark, or light.") + "\n")
	b.WriteString(st.Dim.Render("Public directory controls finger@/whois@ user listings and who@ presence.") + "\n")
	b.WriteString(st.Dim.Render("from: ") + st.Dim.Render(ansi.Truncate(preview, inner-8, "…")) + "\n\n")

	field := func(label string, focus int, input textinput.Model) {
		style := st.FieldLabel
		if m.settingsFocus == focus {
			style = st.FieldLabelOn
		}
		b.WriteString(style.Render(label) + "\n")
		input.SetWidth(inner)
		b.WriteString(input.View() + "\n")
	}
	field("display name", 0, m.settingsName)
	field("signature", 1, m.settingsSig)
	tzLabel := "timezone (IANA, optional)"
	if tz := strings.TrimSpace(m.settingsTZ.Value()); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			tzLabel = "timezone · now " + time.Now().In(loc).Format("15:04 MST")
		} else {
			tzLabel = "timezone · unknown name"
		}
	}
	field(tzLabel, 2, m.settingsTZ)
	field("theme (auto, dark, light)", 3, m.settingsTheme)
	field("terminal notifications (on/off)", 4, m.settingsNotify)
	field("public directory (on/off)", 5, m.settingsDirectory)
	switch {
	case m.settingsBusy:
		b.WriteString(st.Dim.Render("saving…") + "\n")
	case m.settingsErr != "":
		b.WriteString(st.ErrorText.Width(inner).Render("! "+m.settingsErr) + "\n")
	default:
		b.WriteString("\n")
	}
	b.WriteString(st.ModalHint.Render("tab switch · enter save · esc cancel"))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- account modals ----------

func (m Model) keyAddModalView() string {
	st := m.styles
	w := 74
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Add an SSH key"))
	b.WriteString("  " + st.Dim.Render("· public key only") + "\n\n")
	b.WriteString(st.Dim.Render("Paste a public key line from another machine, e.g.\ncat ~/.ssh/id_ed25519.pub. Only the public key and its\nfingerprint are stored.") + "\n\n")
	b.WriteString(st.FieldLabelOn.Render("public key") + "\n")
	m.keyInput.SetWidth(inner)
	b.WriteString(m.keyInput.View() + "\n")
	switch {
	case m.keyBusy:
		b.WriteString(st.Dim.Render("checking key…") + "\n")
	case m.keyErr != "":
		b.WriteString(st.ErrorText.Width(inner).Render("! "+m.keyErr) + "\n")
	default:
		b.WriteString("\n")
	}
	b.WriteString(st.ModalHint.Render("enter add key · esc cancel"))
	return st.ModalBox.Width(w).Render(b.String())
}

func (m Model) recoveryModalView() string {
	st := m.styles
	w := 68
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	cmd := "ssh recover@" + m.mailDomain() + " -p " + m.sshPort()

	var b strings.Builder
	if m.recoveryFor == "" {
		b.WriteString(st.ModalTitle.Render("Recovery codes"))
		b.WriteString("  " + st.Faint.Render("· shown once") + "\n\n")
		b.WriteString(st.Dim.Render("Save these somewhere safe. Each code works once to add a new\nSSH key from recover@ — they won't be shown again.") + "\n\n")
		codeStyle := st.FuchsiaText.Bold(true)
		cols := 2
		if inner < 34 {
			cols = 1
		}
		for i := 0; i < len(m.recoveryCodes); i += cols {
			line := "  " + codeStyle.Render(m.recoveryCodes[i])
			if cols == 2 && i+1 < len(m.recoveryCodes) {
				line += "    " + codeStyle.Render(m.recoveryCodes[i+1])
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
		b.WriteString(st.FieldLabel.Render("recover from another machine:") + "\n")
		b.WriteString("  " + st.IndigoText.Render(ansi.Truncate(cmd, inner-2, "…")) + "\n\n")
		b.WriteString(st.ModalHint.Render("esc close — copy these codes now"))
	} else {
		b.WriteString(st.ModalTitle.Render("Recovery code"))
		b.WriteString("  " + st.Faint.Render("· one-time") + "\n\n")
		b.WriteString(st.Dim.Render("Give this code to "+m.recoveryFor+". They connect with a new SSH key:") + "\n")
		b.WriteString("  " + st.IndigoText.Render(ansi.Truncate(cmd, inner-2, "…")) + "\n\n")
		if len(m.recoveryCodes) > 0 {
			b.WriteString(centerIn(st.FuchsiaText.Bold(true).Render(m.recoveryCodes[0]), inner) + "\n\n")
		}
		b.WriteString(st.Dim.Render("Enter their username and this code in the wizard. It works\nonce and enrolls the key they connect with.") + "\n\n")
		b.WriteString(st.ModalHint.Render("esc close"))
	}
	return st.ModalBox.Width(w).Render(b.String())
}

func (m Model) usersModalView() string {
	st := m.styles
	w := 72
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
	b.WriteString(st.ModalTitle.Render("Accounts"))
	b.WriteString("  " + st.Dim.Render("· owner only") + "\n\n")
	switch {
	case !m.liveInbox():
		b.WriteString(st.Dim.Render("Accounts are listed in live sessions."))
	case !m.usersLoaded && m.usersErr == "":
		b.WriteString(st.Dim.Render("loading accounts…"))
	case m.usersErr != "":
		b.WriteString(st.ErrorText.Width(inner).Render("! " + m.usersErr))
	case len(m.users) == 0:
		b.WriteString(st.Dim.Render("No accounts yet."))
	default:
		for i, u := range m.users {
			if i >= maxRows {
				b.WriteString(st.Dim.Render(fmt.Sprintf("… and %d more", len(m.users)-maxRows)) + "\n")
				break
			}
			line := st.Bold.Render(u.Username)
			if u.IsOwner {
				line += " " + st.FuchsiaText.Render("owner")
			}
			b.WriteString(line + "\n")
			meta := fmt.Sprintf("%d key%s · %d recovery code%s · joined %s",
				u.KeyCount, plural(u.KeyCount),
				u.RecoveryCount, plural(u.RecoveryCount),
				u.CreatedAt.In(m.location()).Format("Jan 2, 2006"))
			b.WriteString("  " + st.Dim.Render(ansi.Truncate(meta, inner-2, "…")) + "\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(st.ModalHint.Render("esc close"))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- delete account ----------

func (m Model) updateDeleteAccountKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.deleteBusy {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		m.deleteInput.Blur()
		m.deleteErr = ""
		return m, nil
	case "enter":
		return m.submitDeleteAccount()
	}
	var cmd tea.Cmd
	m.deleteInput, cmd = m.deleteInput.Update(msg)
	m.deleteErr = ""
	return m, cmd
}

func (m Model) submitDeleteAccount() (tea.Model, tea.Cmd) {
	confirm := strings.ToLower(strings.TrimSpace(m.deleteInput.Value()))
	if confirm == "" {
		m.deleteErr = "type your username to confirm"
		return m, nil
	}
	if confirm != m.account.Username {
		m.deleteErr = "that doesn't match — type " + m.account.Username + " to confirm"
		return m, nil
	}
	if !m.liveInbox() {
		m.modal = modalNone
		m.deleteInput.Blur()
		m.deleteInput.SetValue("")
		m.deleteErr = ""
		m.toastNow("Account deleted", false)
		return m, m.toastCmd()
	}
	m.deleteBusy = true
	m.deleteErr = ""
	return m, m.deleteAccountCmd(confirm)
}

func (m Model) deleteAccountCmd(confirm string) tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		return accountDeletedMsg{err: backend.DeleteAccount(confirm)}
	}
}

func (m Model) finishAccountDeleted(msg accountDeletedMsg) (tea.Model, tea.Cmd) {
	m.deleteBusy = false
	if msg.err != nil {
		m.deleteErr = msg.err.Error()
		return m, nil
	}
	m.modal = modalNone
	m.deleteInput.Blur()
	m.deleteInput.SetValue("")
	m.deleteErr = ""
	return m, tea.Quit
}

func (m Model) deleteAccountModalView() string {
	st := m.styles
	w := 74
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Delete account"))
	b.WriteString("  " + st.Faint.Render("· permanent") + "\n\n")
	b.WriteString(st.WarnBox.Width(inner).Render(
		st.WarnText.Render("This permanently deletes @"+m.account.Username+" and all mail, SSH keys,\ndrafts, rules, recovery codes, and activity. It cannot be undone."),
	) + "\n\n")
	b.WriteString(st.FieldLabel.Render("type "+m.account.Username+" to confirm") + "\n")
	m.deleteInput.SetWidth(inner)
	b.WriteString(m.deleteInput.View() + "\n")
	switch {
	case m.deleteBusy:
		b.WriteString(st.Dim.Render("deleting account…") + "\n")
	case m.deleteErr != "":
		b.WriteString(st.ErrorText.Width(inner).Render("! "+m.deleteErr) + "\n")
	default:
		b.WriteString("\n")
	}
	b.WriteString(st.ModalHint.Render("enter delete account · esc cancel"))
	return st.ModalBox.Width(w).Render(b.String())
}

// ---------- account activity ----------

func (m Model) loadActivityCmd() tea.Cmd {
	backend := m.inboxBackend
	if backend == nil {
		return nil
	}
	return func() tea.Msg {
		events, err := backend.Activity()
		return activityLoadedMsg{events: events, err: err}
	}
}

func (m Model) finishActivityLoaded(msg activityLoadedMsg) (tea.Model, tea.Cmd) {
	m.activityLoaded = true
	if msg.err != nil {
		m.activityErr = msg.err.Error()
		return m, nil
	}
	m.activityErr = ""
	m.activity = msg.events
	return m, nil
}

func activityKindLabel(kind string) string {
	switch kind {
	case "account_created":
		return "account created"
	case "key_added":
		return "key added"
	case "key_removed":
		return "key removed"
	case "key_relabeled":
		return "key renamed"
	case "recovery_generated":
		return "recovery codes"
	case "recovery_used":
		return "recovery used"
	case "recovery_minted":
		return "recovery minted"
	case "recovery_minted_for":
		return "owner action"
	case "settings_changed":
		return "settings"
	default:
		return strings.ReplaceAll(kind, "_", " ")
	}
}

func (m Model) updateActivityKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "?", "q", "enter":
		m.modal = modalNone
	case "/":
		m.modal = modalCommand
		m.cmdError = ""
		m.cmdSel = 0
		value := "activity"
		if m.activityFilter != "" {
			value += " " + m.activityFilter
		}
		m.cmdInput.SetValue(value)
		m.cmdInput.CursorEnd()
		m.cmdHistIdx = len(m.cmdHistory)
		return m, m.cmdInput.Focus()
	case "c", "x":
		m.activityFilter = ""
	}
	return m, nil
}

func (m Model) activityModalView() string {
	st := m.styles
	w := 78
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	maxEvents := (m.height - 12) / 2
	if maxEvents < 3 {
		maxEvents = 3
	}

	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Account activity"))
	subtitle := "· " + m.account.Email
	if m.activityFilter != "" {
		subtitle += " · filter: " + m.activityFilter
	}
	b.WriteString("  " + st.Dim.Render(subtitle) + "\n\n")
	events := filterActivity(m.activity, m.activityFilter)
	switch {
	case m.liveInbox() && !m.activityLoaded && m.activityErr == "":
		b.WriteString(st.Dim.Render("loading activity…"))
	case m.activityErr != "":
		b.WriteString(st.ErrorText.Width(inner).Render("! " + m.activityErr))
	case len(m.activity) == 0:
		b.WriteString(st.Dim.Render("No account activity yet."))
	case len(events) == 0:
		b.WriteString(st.Dim.Render("No activity matches “" + m.activityFilter + "” — press c to clear."))
	default:
		for i, e := range events {
			if i >= maxEvents {
				b.WriteString(st.Dim.Render(fmt.Sprintf("… and %d more", len(events)-maxEvents)) + "\n")
				break
			}
			when := e.At.In(m.location()).Format("Jan 2, 2006 · 15:04")
			if e.At.IsZero() {
				when = ""
			}
			line := st.Bold.Render(activityKindLabel(e.Kind))
			if when != "" {
				line += "  " + st.Faint.Render(when)
			}
			b.WriteString(line + "\n")
			detail := "  " + st.Dim.Render(ansi.Truncate(e.Detail, inner-2, "…"))
			if e.Actor != "" && e.Actor != m.account.Username {
				detail += " " + st.Faint.Render("· by "+e.Actor)
			}
			b.WriteString(detail + "\n")
		}
	}
	b.WriteString("\n")
	hint := "esc close · / filter · kind:, actor:, since:, before:"
	if m.activityFilter != "" {
		hint = "/ edit filter · c clear · esc close"
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}

func labActivity() []ActivityInfo {
	now := time.Now()
	return []ActivityInfo{
		{Kind: "login", Detail: "signed in with ed25519 SHA256:8Kd2…q9Xa", Actor: "oliver", At: now.Add(-2 * time.Minute)},
		{Kind: "settings_changed", Detail: "updated display name and signature", Actor: "oliver", At: now.Add(-18 * time.Minute)},
		{Kind: "key_added", Detail: "added ed25519 key SHA256:Qw3r…7LmZ (yubikey-5c)", Actor: "oliver", At: now.Add(-24 * time.Hour)},
		{Kind: "recovery_generated", Detail: "generated 8 one-time recovery codes (previous unused codes revoked)", Actor: "oliver", At: now.Add(-48 * time.Hour)},
		{Kind: "recovery_minted", Detail: "owner minted a one-time recovery code", Actor: "oliver", At: now.Add(-72 * time.Hour)},
		{Kind: "account_created", Detail: "owner account created", Actor: "oliver", At: now.Add(-7 * 24 * time.Hour)},
	}
}

func labKeyType(t string) string {
	t = strings.TrimPrefix(t, "ssh-")
	if strings.HasPrefix(t, "ecdsa-sha2-") {
		return "ecdsa"
	}
	return t
}

// ---------- lab helpers ----------

func labRecoveryCodes(n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		c, err := mail.MintRecoveryCode(rand.Reader)
		if err != nil {
			c = "XXXX-XXXX-XXXX"
		}
		out = append(out, c)
	}
	return out
}
