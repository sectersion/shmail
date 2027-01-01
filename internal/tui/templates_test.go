package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestComposeTemplatesInsertAndManage(t *testing.T) {
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		templates: []ComposeTemplateInfo{
			{Name: "Intro", Body: "Hi there!"},
			{Name: "Signoff", Body: "— Oliver"},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, "c")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose {
		t.Fatalf("compose modal = %v", m.modal)
	}
	m, cmd = press(t, m, "ctrl+t")
	m = settleCmd(t, m, cmd)
	if m.modal != modalTemplates || !m.templatesLoaded || len(m.templates) != 2 {
		t.Fatalf("templates modal=%v loaded=%v templates=%+v err=%q", m.modal, m.templatesLoaded, m.templates, m.templatesErr)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Compose templates", "Intro", "Hi there!", "Signoff", "— Oliver"} {
		if !strings.Contains(view, want) {
			t.Fatalf("templates modal missing %q:\n%s", want, view)
		}
	}
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose || m.compose.body.Value() != "Hi there!" {
		t.Fatalf("inserted body=%q modal=%v", m.compose.body.Value(), m.modal)
	}

	m, cmd = press(t, m, "ctrl+t")
	m = settleCmd(t, m, cmd)
	m, _ = press(t, m, "down")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	body := m.compose.body.Value()
	if !strings.Contains(body, "Hi there!") || !strings.Contains(body, "— Oliver") {
		t.Fatalf("appended body = %q", body)
	}

	m, cmd = press(t, m, "ctrl+t")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose {
		t.Fatalf("esc from templates should return to compose, modal=%v", m.modal)
	}
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)

	m, _ = press(t, m, ":")
	m.cmdInput.SetValue(`template add closing Thanks\nCheers`)
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.templateSaves) != 1 || backend.templateSaves[0].Name != "closing" || backend.templateSaves[0].Body != "Thanks\nCheers" {
		t.Fatalf("template saves = %+v", backend.templateSaves)
	}
	if !strings.Contains(m.toast, "Template saved: closing") {
		t.Fatalf("save toast = %q", m.toast)
	}
	foundClosing := false
	for _, tpl := range m.templates {
		if tpl.Name == "closing" && tpl.Body == "Thanks\nCheers" {
			foundClosing = true
		}
	}
	if !foundClosing {
		t.Fatalf("saved template missing from list: %+v", m.templates)
	}

	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("templates")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalTemplates {
		t.Fatalf("templates command modal=%v", m.modal)
	}
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.templateDeletes) != 1 || backend.templateDeletes[0] != "closing" {
		t.Fatalf("template deletes = %v", backend.templateDeletes)
	}
	if len(m.templates) != 2 {
		t.Fatalf("templates after delete = %+v", m.templates)
	}
	if !strings.Contains(m.toast, "Template deleted") {
		t.Fatalf("delete toast = %q", m.toast)
	}
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose || strings.TrimSpace(m.compose.body.Value()) == "" {
		t.Fatalf("template should open new compose, modal=%v body=%q", m.modal, m.compose.body.Value())
	}
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)

	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("template delete Signoff")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.templateDeletes) != 2 || backend.templateDeletes[1] != "Signoff" {
		t.Fatalf("template delete command = %v", backend.templateDeletes)
	}

	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("template add onlyname")
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCommand || !strings.Contains(m.cmdError, "usage: :template add") {
		t.Fatalf("invalid add modal=%v err=%q", m.modal, m.cmdError)
	}
}

func TestComposeTemplatesLoadError(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads(), templateErr: errors.New("boom")}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, ":")
	m.cmdInput.SetValue("templates")
	m, cmd := press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), "couldn't load templates") {
		t.Fatalf("load error view missing:\n%s", ansi.Strip(m.View().Content))
	}
	m, _ = press(t, m, "esc")
	m, cmd = press(t, m, "c")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "ctrl+t")
	m = settleCmd(t, m, cmd)
	m, _ = press(t, m, "esc")
	if m.modal != modalCompose {
		t.Fatalf("esc should return to compose after error, modal=%v", m.modal)
	}
}
