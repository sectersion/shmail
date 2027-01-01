package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSettingsDirectoryToggle(t *testing.T) {
	backend := &fakeInboxBackend{
		threads:  liveThreads(),
		settings: SettingsInfo{Theme: "auto"},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.settingsDirectory.Value() != "on" {
		t.Fatalf("default directory field = %q, want on", m.settingsDirectory.Value())
	}
	m, _ = press(t, m, "shift+tab")
	if m.settingsFocus != 5 {
		t.Fatalf("shift+tab focus = %d, want directory", m.settingsFocus)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "public directory (on/off)") {
		t.Fatalf("settings view missing directory field:\n%s", view)
	}

	m.settingsDirectory.SetValue("off")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.saveSettingsCalls) != 1 || !backend.saveSettingsCalls[0].DirectoryHidden {
		t.Fatalf("save calls = %+v", backend.saveSettingsCalls)
	}
	if !m.account.DirectoryHidden || m.modal != modalNone {
		t.Fatalf("account hidden=%v modal=%v", m.account.DirectoryHidden, m.modal)
	}

	// Invalid value stays in the modal with a clear error.
	m, cmd = press(t, m, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.settingsDirectory.Value() != "off" {
		t.Fatalf("loaded hidden field = %q, want off", m.settingsDirectory.Value())
	}
	m.settingsDirectory.SetValue("maybe")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalSettings || !strings.Contains(m.settingsErr, "public directory must be on or off") {
		t.Fatalf("modal=%v err=%q", m.modal, m.settingsErr)
	}
	if len(backend.saveSettingsCalls) != 1 {
		t.Fatalf("invalid save should not call backend: %+v", backend.saveSettingsCalls)
	}

	// Lab mode applies the setting locally.
	lab := newTestLab(120, 34)
	lab, cmd = press(t, lab, ":", "s", "e", "t", "t", "i", "n", "g", "s", "enter")
	lab = settleCmd(t, lab, cmd)
	lab.settingsDirectory.SetValue("off")
	lab, cmd = press(t, lab, "enter")
	lab = settleCmd(t, lab, cmd)
	if !lab.account.DirectoryHidden || lab.modal != modalNone {
		t.Fatalf("lab hidden=%v modal=%v", lab.account.DirectoryHidden, lab.modal)
	}
}
