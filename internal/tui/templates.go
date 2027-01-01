package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type templatesMsg struct {
	templates []ComposeTemplateInfo
	err       error
}

type templateSavedMsg struct {
	name string
	body string
	err  error
}

type templateDeletedMsg struct {
	name string
	err  error
}

func (m Model) templateStore() (TemplateStore, bool) {
	store, ok := m.inboxBackend.(TemplateStore)
	return store, ok
}

func (m Model) loadTemplatesCmd() tea.Cmd {
	store, ok := m.templateStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		templates, err := store.ComposeTemplates()
		return templatesMsg{templates: templates, err: err}
	}
}

func (m Model) saveTemplateCmd(name, body string) tea.Cmd {
	store, ok := m.templateStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return templateSavedMsg{name: name, body: body, err: store.SaveComposeTemplate(name, body)}
	}
}

func (m Model) deleteTemplateCmd(name string) tea.Cmd {
	store, ok := m.templateStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return templateDeletedMsg{name: name, err: store.DeleteComposeTemplate(name)}
	}
}

func (m Model) finishTemplates(msg templatesMsg) (tea.Model, tea.Cmd) {
	m.templatesLoaded = true
	if msg.err != nil {
		m.templatesErr = "couldn't load templates — try :templates again"
		return m, nil
	}
	m.templatesErr = ""
	m.templates = msg.templates
	m.clampTemplateSelection()
	return m, nil
}

func (m Model) finishTemplateSaved(msg templateSavedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't save template — try again", true)
		return m, m.toastCmd()
	}
	found := false
	for i := range m.templates {
		if m.templates[i].Name == msg.name {
			m.templates[i].Body = msg.body
			found = true
			break
		}
	}
	if !found {
		m.templates = append(m.templates, ComposeTemplateInfo{Name: msg.name, Body: msg.body})
	}
	sort.SliceStable(m.templates, func(i, j int) bool {
		li, lj := strings.ToLower(m.templates[i].Name), strings.ToLower(m.templates[j].Name)
		if li != lj {
			return li < lj
		}
		return m.templates[i].Name < m.templates[j].Name
	})
	m.clampTemplateSelection()
	m.toastNow("Template saved: "+msg.name, false)
	return m, m.toastCmd()
}

func (m Model) finishTemplateDeleted(msg templateDeletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't delete template — try again", true)
		return m, m.toastCmd()
	}
	for i, tpl := range m.templates {
		if tpl.Name == msg.name {
			m.templates = append(m.templates[:i], m.templates[i+1:]...)
			break
		}
	}
	m.clampTemplateSelection()
	m.toastNow("Template deleted", false)
	return m, m.toastCmd()
}

func (m *Model) clampTemplateSelection() {
	if len(m.templates) == 0 {
		m.templateSel = 0
		return
	}
	if m.templateSel >= len(m.templates) {
		m.templateSel = len(m.templates) - 1
	}
	if m.templateSel < 0 {
		m.templateSel = 0
	}
}

func parseTemplateAdd(rest string) (name, body string, ok bool) {
	s := strings.TrimSpace(rest)
	if len(s) < 3 || !strings.EqualFold(s[:3], "add") {
		return "", "", false
	}
	if len(s) > 3 {
		r := rune(s[3])
		if !unicode.IsSpace(r) {
			return "", "", false
		}
	}
	s = strings.TrimSpace(s[3:])
	if s == "" {
		return "", "", false
	}
	idx := strings.IndexFunc(s, unicode.IsSpace)
	if idx < 0 {
		return "", "", false
	}
	name = strings.TrimSpace(s[:idx])
	body = strings.TrimSpace(s[idx:])
	if name == "" || body == "" {
		return "", "", false
	}
	body = strings.ReplaceAll(body, `\n`, "\n")
	body = strings.ReplaceAll(body, `\t`, "\t")
	return name, body, true
}

func (m Model) useTemplate(tpl ComposeTemplateInfo) (tea.Model, tea.Cmd) {
	body := strings.TrimSpace(tpl.Body)
	if m.templateReturnCompose {
		existing := strings.TrimRight(m.compose.body.Value(), "\n")
		switch {
		case strings.TrimSpace(existing) == "":
			m.compose.body.SetValue(body)
		case !strings.Contains(existing, body):
			m.compose.body.SetValue(existing + "\n\n" + body)
		}
		m.compose.focus = composeFocusBody
		m.compose.err = ""
		m.templateReturnCompose = false
		m.modal = modalCompose
		return m, m.focusComposeField()
	}
	m.modal = modalNone
	m.templateReturnCompose = false
	_ = m.openCompose("new")
	m.compose.body.SetValue(body)
	m.compose.focus = composeFocusBody
	return m, m.focusComposeField()
}

func (m Model) updateTemplatesKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		if m.templateReturnCompose {
			m.templateReturnCompose = false
			m.modal = modalCompose
			return m, m.focusComposeField()
		}
		m.modal = modalNone
	case "up", "k":
		if m.templateSel > 0 {
			m.templateSel--
		}
	case "down", "j":
		if m.templateSel < len(m.templates)-1 {
			m.templateSel++
		}
	case "enter":
		if len(m.templates) == 0 {
			return m, nil
		}
		m.clampTemplateSelection()
		return m.useTemplate(m.templates[m.templateSel])
	case "d", "delete":
		if len(m.templates) == 0 || !m.liveInbox() {
			return m, nil
		}
		if _, ok := m.templateStore(); !ok {
			return m, nil
		}
		m.clampTemplateSelection()
		return m, m.deleteTemplateCmd(m.templates[m.templateSel].Name)
	}
	return m, nil
}

func (m Model) templatesModalView() string {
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
	b.WriteString(st.ModalTitle.Render("Compose templates"))
	b.WriteString("  " + st.Dim.Render("· reusable message bodies") + "\n\n")
	switch {
	case !m.liveInbox() && len(m.templates) == 0:
		b.WriteString(st.Dim.Render("Templates are stored in live sessions."))
	case !m.templatesLoaded && m.templatesErr == "":
		b.WriteString(st.Dim.Render("loading templates…"))
	case m.templatesErr != "":
		b.WriteString(st.ErrorText.Render("! " + m.templatesErr))
	case len(m.templates) == 0:
		b.WriteString(st.Dim.Render("No templates yet — :template add <name> <body>"))
	default:
		m.clampTemplateSelection()
		start := 0
		if m.templateSel >= maxRows {
			start = m.templateSel - maxRows + 1
		}
		if start+maxRows > len(m.templates) {
			start = len(m.templates) - maxRows
		}
		if start < 0 {
			start = 0
		}
		end := start + maxRows
		if end > len(m.templates) {
			end = len(m.templates)
		}
		if start > 0 {
			b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d above", start)) + "\n")
		}
		for i := start; i < end; i++ {
			tpl := m.templates[i]
			marker := "  "
			if i == m.templateSel {
				marker = st.FuchsiaText.Bold(true).Render("› ")
			}
			preview := strings.Join(strings.Fields(tpl.Body), " ")
			line := marker + st.SubjectSel.Render(tpl.Name) + st.Dim.Render(" — "+preview)
			b.WriteString(ansi.Truncate(line, inner, "…") + "\n")
		}
		if end < len(m.templates) {
			b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d below", len(m.templates)-end)) + "\n")
		}
	}
	b.WriteString("\n")
	hint := "esc close"
	if len(m.templates) > 0 {
		hint = "↑/↓ move · enter insert · d delete · esc close"
		if m.templateReturnCompose {
			hint = "↑/↓ move · enter insert · d delete · esc back"
		}
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}
