package tui

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestRegisterPaste(t *testing.T) {
	backend := &fakeRegisterBackend{}
	m := NewRegisterSession(backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = nm.(Model)

	nm, _ = m.Update(tea.PasteMsg{Content: "  sh-7k2q 9fma\n"})
	m = nm.(Model)
	if got := m.reg.invite.Value(); got != "SH-7K2Q-9FMA" {
		t.Fatalf("pasted invite = %q, want SH-7K2Q-9FMA", got)
	}
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if backend.lastCode != "SH-7K2Q-9FMA" || m.reg.step != regStepUsername {
		t.Fatalf("lastCode=%q step=%d err=%q", backend.lastCode, m.reg.step, m.reg.err)
	}

	nm, _ = m.Update(tea.PasteMsg{Content: "  Maya@shmail.test \n"})
	m = nm.(Model)
	if got := m.reg.username.Value(); got != "maya" {
		t.Fatalf("pasted username = %q, want maya", got)
	}
}

func TestLiveInboxKeyManagement(t *testing.T) {
	added := time.Date(2026, 12, 24, 16, 2, 0, 0, time.Local)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		keys: []SSHKeyInfo{
			{ID: "k1", Label: "laptop", Type: "ed25519", Fingerprint: "SHA256:one", Added: added, Current: true},
			{ID: "k2", Label: "backup", Type: "ed25519", Fingerprint: "SHA256:two", Added: added},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalKeys {
		t.Fatalf("modal = %v, want keys", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "No recovery codes yet.") || !strings.Contains(view, "laptop") || !strings.Contains(view, "backup") {
		t.Fatalf("keys modal view:\n%s", view)
	}
	m, _ = press(t, m, "esc")

	// :keys add opens the paste modal, sanitizes pasted text, and enrolls.
	m, _ = press(t, m, ":", "k", "e", "y", "s", " ", "a", "d", "d", "enter")
	if m.modal != modalKeyAdd {
		t.Fatalf("modal = %v, want key add", m.modal)
	}
	line := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAInewkey new@laptop"
	nm, _ := m.Update(tea.PasteMsg{Content: "  " + line + "  \n"})
	m = nm.(Model)
	if got := m.keyInput.Value(); got != line {
		t.Fatalf("pasted key = %q, want %q", got, line)
	}
	m, cmd = press(t, m, "enter")
	if !m.keyBusy {
		t.Fatal("submit should mark key busy")
	}
	m = settleCmd(t, m, cmd)
	if len(backend.addKeyCalls) != 1 || backend.addKeyCalls[0] != line {
		t.Fatalf("AddKey calls = %v", backend.addKeyCalls)
	}
	if m.modal != modalNone || m.keyBusy || !strings.Contains(m.toast, "Key added") {
		t.Fatalf("modal=%v busy=%v toast=%q keyErr=%q", m.modal, m.keyBusy, m.toast, m.keyErr)
	}
	if len(m.sshKeys) != 3 {
		t.Fatalf("reloaded keys = %d, want 3", len(m.sshKeys))
	}

	// A backend rejection stays in the modal with the error.
	backend.addKeyErr = errors.New("that's a private key — paste the public key from your .pub file instead")
	m, _ = press(t, m, ":", "k", "e", "y", "s", " ", "a", "d", "d", "enter")
	m = typeText(t, m, "-----BEGIN")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalKeyAdd || m.keyBusy || !strings.Contains(m.keyErr, "private key") {
		t.Fatalf("modal=%v busy=%v keyErr=%q", m.modal, m.keyBusy, m.keyErr)
	}
	backend.addKeyErr = nil
	m, _ = press(t, m, "esc")

	// :keys remove <n> deletes by id and reloads.
	m, cmd = press(t, m, ":", "k", "e", "y", "s", " ", "r", "e", "m", "o", "v", "e", " ", "1", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.removeKeyCalls) != 1 || backend.removeKeyCalls[0] != "k1" {
		t.Fatalf("RemoveKey calls = %v", backend.removeKeyCalls)
	}
	if !strings.Contains(m.toast, "Removed laptop") || len(m.sshKeys) != 2 {
		t.Fatalf("toast=%q keys=%d", m.toast, len(m.sshKeys))
	}
	m, _ = press(t, m, "esc")

	// Refusing the last key surfaces the backend error.
	backend.removeKeyErr = errors.New("you can't remove the last key on your account — add another key first")
	m, cmd = press(t, m, ":", "k", "e", "y", "s", " ", "r", "e", "m", "o", "v", "e", " ", "1", "enter")
	m = settleCmd(t, m, cmd)
	if !m.toastErr || !strings.Contains(m.toast, "last key") {
		t.Fatalf("toast=%q err=%v", m.toast, m.toastErr)
	}
	backend.removeKeyErr = nil
	m, _ = press(t, m, "esc")

	// :keys label <n> <name> renames and reloads.
	m, cmd = press(t, m, ":", "k", "e", "y", "s", " ", "l", "a", "b", "e", "l", " ", "1", " ", "w", "o", "r", "k", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.renameKeyCalls) != 1 || backend.renameKeyCalls[0] != "k2:work" {
		t.Fatalf("RenameKey calls = %v", backend.renameKeyCalls)
	}
	if !strings.Contains(m.toast, "Renamed key to work") {
		t.Fatalf("toast = %q", m.toast)
	}
	m, _ = press(t, m, "esc")

	// Usage errors stay in the command palette.
	m, _ = press(t, m, ":", "k", "e", "y", "s", " ", "r", "e", "m", "o", "v", "e", "enter")
	if m.modal != modalCommand || !strings.Contains(m.cmdError, "usage") {
		t.Fatalf("modal=%v err=%q", m.modal, m.cmdError)
	}
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, ":", "k", "e", "y", "s", " ", "r", "e", "m", "o", "v", "e", " ", "9", "enter")
	if m.modal != modalCommand || !strings.Contains(m.cmdError, "no key 9") {
		t.Fatalf("modal=%v err=%q", m.modal, m.cmdError)
	}
}

func TestLiveInboxRecoveryAndAdminCommands(t *testing.T) {
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		generatedCodes: []string{
			"AAAA-2222-3333", "BBBB-2222-3333", "CCCC-2222-3333", "DDDD-2222-3333",
			"EEEE-2222-3333", "FFFF-2222-3333", "GGGG-2222-3333", "HHHH-2222-3333",
		},
		mintRecoveryCode: "K7QM-2XPA-9RTF",
		users: []UserInfo{
			{Username: "oliver", IsOwner: true, CreatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), KeyCount: 2, RecoveryCount: 8},
			{Username: "maya", IsOwner: false, CreatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), KeyCount: 1, RecoveryCount: 1},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	// :recovery shows codes once, then clears them on close.
	m, cmd := press(t, m, ":", "r", "e", "c", "o", "v", "e", "r", "y", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalRecovery {
		t.Fatalf("modal = %v, want recovery", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Recovery codes", "AAAA-2222-3333", "HHHH-2222-3333", "shown once", "ssh recover@"} {
		if !strings.Contains(view, want) {
			t.Errorf("recovery modal missing %q:\n%s", want, view)
		}
	}
	if m.recoveryCount != 8 || len(m.recoveryCodes) != 8 {
		t.Fatalf("recoveryCount=%d codes=%d", m.recoveryCount, len(m.recoveryCodes))
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone || len(m.recoveryCodes) != 0 {
		t.Fatalf("closing recovery modal: modal=%v codes=%v", m.modal, m.recoveryCodes)
	}

	// :recover <username> mints one code for that user.
	m, cmd = press(t, m, ":", "r", "e", "c", "o", "v", "e", "r", " ", "m", "a", "y", "a", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalRecovery {
		t.Fatalf("modal = %v, want recovery", m.modal)
	}
	if len(backend.mintRecoveryCalls) != 1 || backend.mintRecoveryCalls[0] != "maya" {
		t.Fatalf("MintRecoveryFor calls = %v", backend.mintRecoveryCalls)
	}
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"Recovery code", "one-time", "Give this code to maya", "K7QM-2XPA-9RTF"} {
		if !strings.Contains(view, want) {
			t.Errorf("admin recovery modal missing %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "esc")

	// :recover without a username is a usage error.
	m, _ = press(t, m, ":", "r", "e", "c", "o", "v", "e", "r", "enter")
	if m.modal != modalCommand || !strings.Contains(m.cmdError, "usage") {
		t.Fatalf("modal=%v err=%q", m.modal, m.cmdError)
	}
	m, _ = press(t, m, "esc")

	// :recover backend error surfaces as a toast.
	backend.mintRecoveryErr = errors.New("no account named ghost — check the spelling")
	m, cmd = press(t, m, ":", "r", "e", "c", "o", "v", "e", "r", " ", "g", "h", "o", "s", "t", "enter")
	m = settleCmd(t, m, cmd)
	if !m.toastErr || !strings.Contains(m.toast, "no account named ghost") {
		t.Fatalf("toast=%q err=%v", m.toast, m.toastErr)
	}
	backend.mintRecoveryErr = nil

	// :users lists accounts with key/recovery counts.
	m, cmd = press(t, m, ":", "u", "s", "e", "r", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalUsers || backend.listUsersCalls != 1 {
		t.Fatalf("modal=%v calls=%d", m.modal, backend.listUsersCalls)
	}
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"Accounts", "oliver", "owner", "maya", "2 keys", "8 recovery codes", "1 recovery code"} {
		if !strings.Contains(view, want) {
			t.Errorf("users modal missing %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "esc")

	// Non-owner cannot mint recovery codes or list accounts.
	mintBefore := len(backend.mintRecoveryCalls)
	nonOwner := newLiveInbox(t, backend, liveAccount(false))
	nonOwner, _ = press(t, nonOwner, ":", "r", "e", "c", "o", "v", "e", "r", " ", "m", "a", "y", "a", "enter")
	if nonOwner.modal != modalCommand || !strings.Contains(nonOwner.cmdError, "owner only") {
		t.Fatalf("non-owner recover modal=%v err=%q", nonOwner.modal, nonOwner.cmdError)
	}
	if len(backend.mintRecoveryCalls) != mintBefore {
		t.Fatalf("non-owner should not call MintRecoveryFor: %v", backend.mintRecoveryCalls)
	}
	nonOwner, _ = press(t, nonOwner, "esc")
	nonOwner, _ = press(t, nonOwner, ":", "u", "s", "e", "r", "s", "enter")
	if nonOwner.modal != modalCommand || !strings.Contains(nonOwner.cmdError, "owner only") {
		t.Fatalf("non-owner users modal=%v err=%q", nonOwner.modal, nonOwner.cmdError)
	}
	if backend.listUsersCalls != 1 {
		t.Fatalf("non-owner should not call ListUsers: calls=%d", backend.listUsersCalls)
	}
}

func TestLiveInboxSettings(t *testing.T) {
	backend := &fakeInboxBackend{
		threads:  liveThreads(),
		settings: SettingsInfo{DisplayName: "Oliver", Signature: "old sig", Timezone: "America/Chicago", Theme: "auto"},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSettings || backend.settingsCalls != 1 {
		t.Fatalf("modal=%v settingsCalls=%d", m.modal, backend.settingsCalls)
	}
	if m.settingsName.Value() != "Oliver" || m.settingsSig.Value() != "old sig" || m.settingsTZ.Value() != "America/Chicago" || m.settingsTheme.Value() != "auto" {
		t.Fatalf("loaded fields = %q / %q / %q / %q", m.settingsName.Value(), m.settingsSig.Value(), m.settingsTZ.Value(), m.settingsTheme.Value())
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Account settings", "from: ", "Oliver <oliver@shmail.test>", "old sig", "timezone", "theme"} {
		if !strings.Contains(view, want) {
			t.Errorf("settings modal missing %q:\n%s", want, view)
		}
	}

	m.settingsName.SetValue("")
	m.settingsSig.SetValue("")
	m.settingsTZ.SetValue("")
	m.settingsTheme.SetValue("")
	nm, _ := m.Update(tea.PasteMsg{Content: "Oliver\nBigbee"})
	m = nm.(Model)
	if got := m.settingsName.Value(); got != "Oliver Bigbee" {
		t.Fatalf("pasted display name = %q", got)
	}
	m, _ = press(t, m, "tab")
	if m.settingsFocus != 1 {
		t.Fatalf("tab focus = %d, want signature", m.settingsFocus)
	}
	m = typeText(t, m, "Sent from shmail")
	m, _ = press(t, m, "tab")
	if m.settingsFocus != 2 {
		t.Fatalf("tab focus = %d, want timezone", m.settingsFocus)
	}
	m = typeText(t, m, "America/New_York")
	m, _ = press(t, m, "tab")
	if m.settingsFocus != 3 {
		t.Fatalf("tab focus = %d, want theme", m.settingsFocus)
	}
	m = typeText(t, m, "light")
	m, cmd = press(t, m, "enter")
	if !m.settingsBusy {
		t.Fatal("saving settings should mark busy")
	}
	m = settleCmd(t, m, cmd)
	if len(backend.saveSettingsCalls) != 1 {
		t.Fatalf("SaveSettings calls = %+v", backend.saveSettingsCalls)
	}
	want := SettingsInfo{DisplayName: "Oliver Bigbee", Signature: "Sent from shmail", Timezone: "America/New_York", Theme: "light"}
	if backend.saveSettingsCalls[0] != want || backend.settings != want {
		t.Fatalf("saved settings = %+v / backend %+v", backend.saveSettingsCalls[0], backend.settings)
	}
	if m.account.Timezone != "America/New_York" || m.account.Theme != "light" || m.dark {
		t.Fatalf("account timezone=%q theme=%q dark=%v", m.account.Timezone, m.account.Theme, m.dark)
	}
	if m.modal != modalNone || m.settingsBusy || !strings.Contains(m.toast, "Settings saved") {
		t.Fatalf("modal=%v busy=%v toast=%q err=%q", m.modal, m.settingsBusy, m.toast, m.settingsErr)
	}

	// A backend save error stays in the modal.
	backend.saveSettingsErr = errors.New("display name is too long — keep it to 80 characters")
	m, cmd = press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSettings || m.settingsBusy || !strings.Contains(m.settingsErr, "too long") {
		t.Fatalf("modal=%v busy=%v err=%q", m.modal, m.settingsBusy, m.settingsErr)
	}
	backend.saveSettingsErr = nil
	m, _ = press(t, m, "esc")
	if m.modal != modalNone || m.settingsName.Focused() || m.settingsSig.Focused() {
		t.Fatalf("closing settings: modal=%v focused=%v/%v", m.modal, m.settingsName.Focused(), m.settingsSig.Focused())
	}

	// A load error is shown without blocking typing.
	backend.settingsErr = errors.New("db down")
	m, cmd = press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSettings || !strings.Contains(m.settingsErr, "couldn't load") {
		t.Fatalf("modal=%v err=%q", m.modal, m.settingsErr)
	}
}

func TestLiveInboxActivity(t *testing.T) {
	at := time.Date(2026, 12, 31, 17, 40, 0, 0, time.Local)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		activity: []ActivityInfo{
			{Kind: "login", Detail: "signed in with ed25519 SHA256:8Kd2…q9Xa", Actor: "oliver", At: at},
			{Kind: "key_added", Detail: "added ed25519 key SHA256:Qw3r…7LmZ (yubikey)", Actor: "oliver", At: at.Add(-time.Hour)},
			{Kind: "recovery_minted", Detail: "owner minted a one-time recovery code", Actor: "owner", At: at.Add(-2 * time.Hour)},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, ":", "a", "c", "t", "i", "v", "i", "t", "y", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalActivity || backend.activityCalls != 1 || !m.activityLoaded {
		t.Fatalf("modal=%v calls=%d loaded=%v", m.modal, backend.activityCalls, m.activityLoaded)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"Account activity", "login", "signed in with ed25519 SHA256:8Kd2…q9Xa",
		"key added", "yubikey", "recovery minted", "by owner",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("activity modal missing %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "esc")
	if m.modal != modalNone {
		t.Fatalf("closing activity modal = %v", m.modal)
	}

	// Empty and error states.
	backend.activity = nil
	m, cmd = press(t, m, ":", "a", "c", "t", "i", "v", "i", "t", "y", "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "No account activity yet.") {
		t.Fatalf("empty activity view:\n%s", view)
	}
	m, _ = press(t, m, "esc")

	backend.activityErr = errors.New("couldn't load account activity right now — try again")
	m, cmd = press(t, m, ":", "a", "c", "t", "i", "v", "i", "t", "y", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalActivity || !strings.Contains(m.activityErr, "couldn't load") {
		t.Fatalf("modal=%v err=%q", m.modal, m.activityErr)
	}
}

func TestLiveInboxUsesAccountTimezone(t *testing.T) {
	at := time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		keys:    []SSHKeyInfo{{ID: "k1", Label: "laptop", Type: "ed25519", Fingerprint: "SHA256:x", Added: at, Current: true}},
		users:   []UserInfo{{Username: "oliver", IsOwner: true, CreatedAt: at, KeyCount: 1}},
		activity: []ActivityInfo{
			{Kind: "login", Detail: "signed in with ed25519 SHA256:x", Actor: "oliver", At: at},
		},
	}
	acct := liveAccount(true)
	acct.Timezone = "America/Chicago"
	m := newLiveInbox(t, backend, acct)

	m, cmd := press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "added Dec 30, 2026") {
		t.Fatalf("keys view did not use timezone:\n%s", view)
	}
	m, _ = press(t, m, "esc")

	m, cmd = press(t, m, ":", "a", "c", "t", "i", "v", "i", "t", "y", "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Dec 30, 2026 · 20:00") {
		t.Fatalf("activity view did not use timezone:\n%s", view)
	}
	m, _ = press(t, m, "esc")

	m, cmd = press(t, m, ":", "u", "s", "e", "r", "s", "enter")
	m = settleCmd(t, m, cmd)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "joined Dec 30, 2026") {
		t.Fatalf("users view did not use timezone:\n%s", view)
	}
}

func TestLiveInboxDeleteAccount(t *testing.T) {
	ownerBackend := &fakeInboxBackend{threads: liveThreads()}
	owner := newLiveInbox(t, ownerBackend, liveAccount(true))
	owner, _ = press(t, owner, ":", "d", "e", "l", "e", "t", "e", "enter")
	if owner.modal != modalCommand || !strings.Contains(owner.cmdError, "owner account") {
		t.Fatalf("owner delete modal=%v err=%q", owner.modal, owner.cmdError)
	}
	if len(ownerBackend.deleteCalls) != 0 {
		t.Fatalf("owner delete reached backend: %v", ownerBackend.deleteCalls)
	}

	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(false))
	m, _ = press(t, m, ":", "d", "e", "l", "e", "t", "e", "enter")
	if m.modal != modalDeleteAccount {
		t.Fatalf("modal = %v, want delete account", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Delete account", "permanently deletes @oliver", "type oliver to confirm", "undone"} {
		if !strings.Contains(view, want) {
			t.Errorf("delete modal missing %q:\n%s", want, view)
		}
	}

	m = typeText(t, m, "maya")
	m, _ = press(t, m, "enter")
	if len(backend.deleteCalls) != 0 || !strings.Contains(m.deleteErr, "doesn't match") {
		t.Fatalf("wrong confirmation calls=%v err=%q", backend.deleteCalls, m.deleteErr)
	}

	m.deleteInput.SetValue("")
	nm, _ := m.Update(tea.PasteMsg{Content: " Oliver@shmail.test\n"})
	m = nm.(Model)
	if got := m.deleteInput.Value(); got != "oliver" {
		t.Fatalf("pasted confirmation = %q, want oliver", got)
	}
	m, cmd := press(t, m, "enter")
	if !m.deleteBusy {
		t.Fatal("deleting account should mark busy")
	}
	m = settleCmd(t, m, cmd)
	if len(backend.deleteCalls) != 1 || backend.deleteCalls[0] != "oliver" {
		t.Fatalf("DeleteAccount calls = %v", backend.deleteCalls)
	}
	if m.modal != modalNone || m.deleteBusy || m.deleteErr != "" {
		t.Fatalf("after delete modal=%v busy=%v err=%q", m.modal, m.deleteBusy, m.deleteErr)
	}

	backend.deleteErr = errors.New("couldn't delete your account right now — try again")
	m, _ = press(t, m, ":", "d", "e", "l", "e", "t", "e", "enter")
	m = typeText(t, m, "oliver")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalDeleteAccount || m.deleteBusy || !strings.Contains(m.deleteErr, "couldn't delete") {
		t.Fatalf("delete error modal=%v busy=%v err=%q", m.modal, m.deleteBusy, m.deleteErr)
	}
}

type fakeRecoverBackend struct {
	domain     string
	port       string
	checkErr   error
	recoverErr error
	account    Account

	checkedUser string
	recovered   string
}

func (f *fakeRecoverBackend) CheckRecoverUsername(username string) error {
	f.checkedUser = username
	return f.checkErr
}

func (f *fakeRecoverBackend) Recover(username, code string) (Account, error) {
	f.recovered = username + "|" + code
	if f.recoverErr != nil {
		return Account{}, f.recoverErr
	}
	acct := f.account
	if acct.Username == "" {
		acct = Account{Username: username, Email: username + "@" + f.Domain()}
	}
	return acct, nil
}

func (f *fakeRecoverBackend) KeyInfo() (string, string) {
	return "ssh-ed25519", "SHA256:newkey"
}

func (f *fakeRecoverBackend) Domain() string {
	if f.domain != "" {
		return f.domain
	}
	return "shmail.test"
}

func (f *fakeRecoverBackend) Port() string { return f.port }

func TestPasteIntoComposeSearchAndCommand(t *testing.T) {
	m := newTestLab(120, 34)
	m, _ = press(t, m, "c")
	nm, _ := m.Update(tea.PasteMsg{Content: "friend@example.com"})
	m = nm.(Model)
	if got := m.compose.to.Value(); got != "friend@example.com" {
		t.Fatalf("pasted To = %q", got)
	}
	m, _ = press(t, m, "tab", "tab", "tab")
	nm, _ = m.Update(tea.PasteMsg{Content: "hello from paste"})
	m = nm.(Model)
	if got := m.compose.subject.Value(); got != "hello from paste" {
		t.Fatalf("pasted subject = %q", got)
	}
	m, _ = press(t, m, "tab")
	nm, _ = m.Update(tea.PasteMsg{Content: "line one\nline two"})
	m = nm.(Model)
	if body := m.compose.body.Value(); !strings.Contains(body, "line one") || !strings.Contains(body, "line two") {
		t.Fatalf("pasted body = %q", body)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, "/")
	nm, _ = m.Update(tea.PasteMsg{Content: "maya"})
	m = nm.(Model)
	if m.query != "maya" {
		t.Fatalf("pasted search query = %q", m.query)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":")
	nm, _ = m.Update(tea.PasteMsg{Content: "keys"})
	m = nm.(Model)
	if got := m.cmdInput.Value(); got != "keys" {
		t.Fatalf("pasted command = %q", got)
	}
}

func TestThreadSnippetTruncatesRunes(t *testing.T) {
	th := Thread{Messages: []Message{{Body: strings.Repeat("é", 100)}}}
	got := th.Snippet()
	if !strings.HasSuffix(got, "…") || len([]rune(got)) != 93 {
		t.Fatalf("Snippet = %q (runes=%d)", got, len([]rune(got)))
	}
	if !utf8.ValidString(got) {
		t.Fatalf("Snippet is not valid UTF-8: %q", got)
	}
}

func TestBackgroundColorUpdateAppliesToInputs(t *testing.T) {
	m := newTestLab(100, 30)
	nm, _ := m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	light := nm.(Model)
	if light.styles.Dark {
		t.Fatal("white background should switch to light styles")
	}
	rb := NewRecoverSession(&fakeRecoverBackend{})
	nm, _ = rb.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	rb = nm.(Model)
	nm, cmd := rb.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	if cmd != nil || nm.(Model).styles.Dark {
		t.Fatal("recover session background update should switch to light styles without extra commands")
	}
}

func TestLiveSearchTrustsServerResults(t *testing.T) {
	backend := &fakeInboxBackend{threads: []Thread{
		{ID: "1", Subject: "hello", FromEmail: "maya@chen.dev", Messages: []Message{{Body: "body"}}},
	}}
	m := newLiveInbox(t, backend, liveAccount(true))
	m.query = "subject:re"
	if got := m.visibleIdx(); len(got) != 1 {
		t.Fatalf("live server-filtered threads were re-filtered locally: visible=%v", got)
	}
}

func TestSearchDateOperatorsInLab(t *testing.T) {
	m := newTestLab(120, 34)
	m.threads = []Thread{
		{ID: "old", Subject: "old", FromEmail: "a@x.dev", Messages: []Message{{Date: "Jan 9, 2026 · 12:00"}}},
		{ID: "day", Subject: "day", FromEmail: "a@x.dev", Messages: []Message{{Date: "Jan 10, 2026 · 12:00"}}},
		{ID: "next", Subject: "next", FromEmail: "a@x.dev", Messages: []Message{{Date: "Jan 11, 2026 · 00:00"}}},
	}
	if !m.matchesQuery(m.threads[0], "before:2026-01-10") {
		t.Fatal("jan 9 should match before:2026-01-10")
	}
	if m.matchesQuery(m.threads[1], "before:2026-01-10") {
		t.Fatal("jan 10 should not match before:2026-01-10")
	}
	if m.matchesQuery(m.threads[1], "after:2026-01-10") {
		t.Fatal("jan 10 should not match after:2026-01-10")
	}
	if !m.matchesQuery(m.threads[2], "after:2026-01-10") {
		t.Fatal("jan 11 should match after:2026-01-10")
	}
	if m.matchesQuery(m.threads[0], "after:2026-01-10") || m.matchesQuery(m.threads[2], "before:2026-01-10") {
		t.Fatal("date operators matched the wrong side")
	}
}

func TestInviteExpiryCountdown(t *testing.T) {
	m := newTestLab(120, 34)
	m, cmd := press(t, m, ":", "i", "n", "v", "i", "t", "e", "enter")
	if m.modal != modalInvite || m.inviteExpires.IsZero() {
		t.Fatalf("modal=%v expires=%v", m.modal, m.inviteExpires)
	}
	if cmd == nil {
		t.Fatal("minting an invite should start the countdown tick")
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "expires at") || !strings.Contains(view, "in 1") {
		t.Fatalf("invite modal missing countdown:\n%s", view)
	}
	m.inviteExpires = time.Now().Add(-time.Second)
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "expired") {
		t.Fatalf("expired invite modal:\n%s", view)
	}
	nm, tickCmd := m.Update(inviteTickMsg{seq: m.inviteSeq})
	if tickCmd == nil {
		t.Fatal("tick should schedule the next countdown tick while modal is open")
	}
	_ = nm
	m.modal = modalNone
	_, stopped := m.Update(inviteTickMsg{seq: m.inviteSeq})
	if stopped != nil {
		t.Fatal("tick should stop once the invite modal is closed")
	}
}

func TestRecoverWizard(t *testing.T) {
	backend := &fakeRecoverBackend{}
	m := NewRecoverSession(backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = nm.(Model)
	if m.screen != screenRecover || m.recover.step != recoverStepUsername {
		t.Fatal("NewRecoverSession should start at username step")
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Recover your account") || !strings.Contains(view, "shmail.test") {
		t.Fatalf("recover username view:\n%s", view)
	}

	nm, _ = m.Update(tea.PasteMsg{Content: "  Maya@shmail.test \n"})
	m = nm.(Model)
	if got := m.recover.username.Value(); got != "maya" {
		t.Fatalf("pasted username = %q, want maya", got)
	}
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if backend.checkedUser != "maya" || m.recover.step != recoverStepCode || m.busy {
		t.Fatalf("checked=%q step=%d busy=%v err=%q", backend.checkedUser, m.recover.step, m.busy, m.recover.err)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Enter a recovery code") || !strings.Contains(view, "maya@shmail.test") {
		t.Fatalf("recover code view:\n%s", view)
	}

	// Malformed codes never reach the backend.
	m = typeText(t, m, "nope")
	m, _ = press(t, m, "enter")
	if !strings.Contains(m.recover.err, "XXXX-XXXX-XXXX") || backend.recovered != "" {
		t.Fatalf("err=%q recovered=%q", m.recover.err, backend.recovered)
	}
	m.recover.code.SetValue("")
	nm, _ = m.Update(tea.PasteMsg{Content: "abcd efgh jklm\n"})
	m = nm.(Model)
	if got := m.recover.code.Value(); got != "ABCD-EFGH-JKLM" {
		t.Fatalf("pasted recovery code = %q", got)
	}
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if backend.recovered != "maya|ABCD-EFGH-JKLM" {
		t.Fatalf("recovered = %q", backend.recovered)
	}
	if m.recover.step != recoverStepDone || m.recover.account.Email != "maya@shmail.test" {
		t.Fatalf("step=%d account=%+v err=%q", m.recover.step, m.recover.account, m.recover.err)
	}
	view = ansi.Strip(m.View().Content)
	for _, want := range []string{"Account recovered", "maya@shmail.test", "SHA256:newkey", "ssh maya@shmail.test -p 2222", "now used"} {
		if !strings.Contains(view, want) {
			t.Errorf("recover done view missing %q:\n%s", want, view)
		}
	}

	// r restarts, keeping the key info.
	m, _ = press(t, m, "r")
	if m.recover.step != recoverStepUsername || m.recover.username.Value() != "" || m.recover.keyFP != "SHA256:newkey" {
		t.Fatalf("after r: step=%d user=%q keyFP=%q", m.recover.step, m.recover.username.Value(), m.recover.keyFP)
	}
	// Done screen enter quits.
	m.recover.step = recoverStepDone
	m, cmd = press(t, m, "enter")
	if !cmdHasQuit(cmd) {
		t.Fatal("enter on recover done should quit")
	}
}

func TestRecoverWizardErrors(t *testing.T) {
	backend := &fakeRecoverBackend{checkErr: errors.New("no account named ghost — check the spelling")}
	m := NewRecoverSession(backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = nm.(Model)
	m = typeText(t, m, "ghost")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.recover.step != recoverStepUsername || !strings.Contains(m.recover.err, "no account named ghost") || m.busy {
		t.Fatalf("step=%d err=%q busy=%v", m.recover.step, m.recover.err, m.busy)
	}

	backend.checkErr = nil
	backend.recoverErr = errors.New("that code isn't valid for ghost — check it and try again")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	m = typeText(t, m, "ABCD-EFGH-JKLM")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.recover.step != recoverStepCode || !strings.Contains(m.recover.err, "isn't valid") || m.busy {
		t.Fatalf("step=%d err=%q busy=%v", m.recover.step, m.recover.err, m.busy)
	}

	// esc from code returns to username.
	m, _ = press(t, m, "esc")
	if m.recover.step != recoverStepUsername {
		t.Fatalf("step after esc = %d, want username", m.recover.step)
	}
}

func TestRecoverWizardLayoutFits(t *testing.T) {
	sizes := [][2]int{{140, 40}, {120, 34}, {100, 30}, {80, 24}, {68, 22}, {60, 20}}
	for _, sz := range sizes {
		for _, step := range []int{recoverStepUsername, recoverStepCode, recoverStepDone} {
			backend := &fakeRecoverBackend{account: Account{Username: "maya", Email: "maya@shmail.test"}}
			m := NewRecoverSession(backend)
			nm, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			m = nm.(Model)
			m.recover.step = step
			m.recover.username.SetValue("maya")
			m.recover.code.SetValue("ABCD-EFGH-JKLM")
			m.recover.account = Account{Username: "maya", Email: "maya@shmail.test"}
			view := m.View().Content
			lines := strings.Split(view, "\n")
			if len(lines) > sz[1] {
				t.Errorf("recover step %d at %dx%d: %d lines, want <= %d", step, sz[0], sz[1], len(lines), sz[1])
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w > sz[0] {
					t.Errorf("recover step %d at %dx%d: line %d width %d > %d: %q", step, sz[0], sz[1], i+1, w, sz[0], ansi.Strip(line))
				}
			}
		}
	}
}
