package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type draftHistoryMsg struct {
	draftID   string
	revisions []DraftRevisionInfo
	err       error
}

type draftRestoredMsg struct {
	draft DraftInfo
	err   error
}

type draftRevisionDeletedMsg struct {
	draftID    string
	revisionID string
	err        error
}

func (m Model) draftHistoryStore() (DraftHistoryStore, bool) {
	store, ok := m.inboxBackend.(DraftHistoryStore)
	return store, ok
}

func (m Model) loadDraftHistoryCmd(draftID string) tea.Cmd {
	store, ok := m.draftHistoryStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		revisions, err := store.DraftRevisions(draftID)
		return draftHistoryMsg{draftID: draftID, revisions: revisions, err: err}
	}
}

func (m Model) restoreDraftRevisionCmd(draftID, revisionID string) tea.Cmd {
	store, ok := m.draftHistoryStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		draft, err := store.RestoreDraftRevision(draftID, revisionID)
		return draftRestoredMsg{draft: draft, err: err}
	}
}

func (m Model) deleteDraftRevisionCmd(draftID, revisionID string) tea.Cmd {
	store, ok := m.draftHistoryStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		err := store.DeleteDraftRevision(draftID, revisionID)
		return draftRevisionDeletedMsg{draftID: draftID, revisionID: revisionID, err: err}
	}
}

func (m *Model) clampDraftHistorySelection() {
	if len(m.draftHistory) == 0 {
		m.draftHistorySel = 0
		return
	}
	if m.draftHistorySel >= len(m.draftHistory) {
		m.draftHistorySel = len(m.draftHistory) - 1
	}
	if m.draftHistorySel < 0 {
		m.draftHistorySel = 0
	}
}

func (m Model) finishDraftHistory(msg draftHistoryMsg) (tea.Model, tea.Cmd) {
	if msg.draftID != m.draftHistoryDraftID {
		return m, nil
	}
	m.draftHistoryLoaded = true
	if msg.err != nil {
		m.draftHistoryErr = "couldn't load draft history — try again"
		return m, nil
	}
	m.draftHistoryErr = ""
	m.draftHistory = msg.revisions
	m.clampDraftHistorySelection()
	return m, nil
}

func (m Model) finishDraftRestored(msg draftRestoredMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't restore that draft version — try again", true)
		return m, m.toastCmd()
	}
	m.toastNow("Draft restored", false)
	cmd := m.openComposeDraft(msg.draft)
	return m, tea.Batch(m.toastCmd(), cmd)
}

func (m Model) finishDraftRevisionDeleted(msg draftRevisionDeletedMsg) (tea.Model, tea.Cmd) {
	if msg.draftID != m.draftHistoryDraftID {
		return m, nil
	}
	if msg.err != nil {
		m.toastNow("Couldn't delete that draft version — try again", true)
		return m, m.toastCmd()
	}
	for i, rev := range m.draftHistory {
		if rev.ID == msg.revisionID {
			m.draftHistory = append(m.draftHistory[:i], m.draftHistory[i+1:]...)
			break
		}
	}
	m.clampDraftHistorySelection()
	m.toastNow("Draft version deleted", false)
	return m, m.toastCmd()
}

func (m Model) updateDraftHistoryKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.modal = modalDrafts
	case "up", "k":
		if m.draftHistorySel > 0 {
			m.draftHistorySel--
		}
	case "down", "j":
		if m.draftHistorySel < len(m.draftHistory)-1 {
			m.draftHistorySel++
		}
	case "enter":
		if len(m.draftHistory) == 0 || !m.liveInbox() {
			return m, nil
		}
		if _, ok := m.draftHistoryStore(); !ok {
			return m, nil
		}
		m.clampDraftHistorySelection()
		return m, m.restoreDraftRevisionCmd(m.draftHistoryDraftID, m.draftHistory[m.draftHistorySel].ID)
	case "d", "delete":
		if len(m.draftHistory) == 0 || !m.liveInbox() {
			return m, nil
		}
		if _, ok := m.draftHistoryStore(); !ok {
			return m, nil
		}
		m.clampDraftHistorySelection()
		return m, m.deleteDraftRevisionCmd(m.draftHistoryDraftID, m.draftHistory[m.draftHistorySel].ID)
	}
	return m, nil
}

func (m Model) draftHistoryModalView() string {
	st := m.styles
	w := 72
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	maxRows := m.height - 16
	if maxRows < 3 {
		maxRows = 3
	}
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Draft history"))
	subject := ""
	for _, d := range m.drafts {
		if d.ID == m.draftHistoryDraftID {
			subject = strings.TrimSpace(d.Subject)
			break
		}
	}
	if subject == "" {
		subject = "(no subject)"
	}
	b.WriteString("  " + st.Dim.Render("· "+ansi.Truncate(subject, inner-22, "…")) + "\n\n")
	switch {
	case !m.liveInbox():
		b.WriteString(st.Dim.Render("Draft history is stored in live sessions."))
	case !m.draftHistoryLoaded && m.draftHistoryErr == "":
		b.WriteString(st.Dim.Render("loading draft history…"))
	case m.draftHistoryErr != "":
		b.WriteString(st.ErrorText.Render("! " + m.draftHistoryErr))
	case len(m.draftHistory) == 0:
		b.WriteString(st.Dim.Render("No previous versions yet — edits are snapshotted as you save."))
	default:
		m.clampDraftHistorySelection()
		start := 0
		if m.draftHistorySel >= maxRows {
			start = m.draftHistorySel - maxRows + 1
		}
		if start+maxRows > len(m.draftHistory) {
			start = len(m.draftHistory) - maxRows
		}
		if start < 0 {
			start = 0
		}
		end := start + maxRows
		if end > len(m.draftHistory) {
			end = len(m.draftHistory)
		}
		loc := m.location()
		if start > 0 {
			b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d above", start)) + "\n")
		}
		for i := start; i < end; i++ {
			rev := m.draftHistory[i]
			marker := "  "
			if i == m.draftHistorySel {
				marker = st.FuchsiaText.Bold(true).Render("› ")
			}
			when := rev.SavedAt.In(loc).Format("Jan 2, 15:04")
			subj := strings.TrimSpace(rev.Subject)
			if subj == "" {
				subj = "(no subject)"
			}
			line1 := marker + st.SubjectSel.Render(ansi.Truncate(subj, inner-20, "…")) + " " + st.Time.Render(when)
			b.WriteString(ansi.Truncate(line1, inner, "…") + "\n")
			preview := strings.Join(strings.Fields(rev.Body), " ")
			if preview == "" {
				preview = "(empty body)"
			}
			b.WriteString("    " + st.Dim.Render(ansi.Truncate(preview, inner-4, "…")) + "\n")
		}
		if end < len(m.draftHistory) {
			b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d below", len(m.draftHistory)-end)) + "\n")
		}
	}
	b.WriteString("\n")
	hint := "esc back"
	if len(m.draftHistory) > 0 {
		hint = "↑/↓ move · enter restore · d delete · esc back"
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}
