package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type searchHistoryMsg struct {
	history []string
	err     error
}

type searchRecordedMsg struct {
	query string
	err   error
}

type savedSearchesMsg struct {
	saved   []SavedSearchInfo
	history []string
	err     error
}

type searchSavedMsg struct {
	name  string
	query string
	err   error
}

type savedSearchDeletedMsg struct {
	name string
	err  error
}

func (m Model) searchStore() (SearchStore, bool) {
	store, ok := m.inboxBackend.(SearchStore)
	return store, ok
}

func (m Model) loadSearchHistoryCmd() tea.Cmd {
	store, ok := m.searchStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		history, err := store.SearchHistory()
		return searchHistoryMsg{history: history, err: err}
	}
}

func (m Model) recordSearchCmd(query string) tea.Cmd {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	store, ok := m.searchStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return searchRecordedMsg{query: query, err: store.RecordSearch(query)}
	}
}

func (m Model) loadSavedSearchesCmd() tea.Cmd {
	store, ok := m.searchStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		saved, err := store.SavedSearches()
		if err != nil {
			return savedSearchesMsg{err: err}
		}
		history, herr := store.SearchHistory()
		if herr != nil {
			history = nil
		}
		return savedSearchesMsg{saved: saved, history: history}
	}
}

func (m Model) saveSearchCmd(name, query string) tea.Cmd {
	store, ok := m.searchStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return searchSavedMsg{name: name, query: query, err: store.SaveSearch(name, query)}
	}
}

func (m Model) deleteSavedSearchCmd(name string) tea.Cmd {
	store, ok := m.searchStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return savedSearchDeletedMsg{name: name, err: store.DeleteSavedSearch(name)}
	}
}

func reverseStrings(in []string) []string {
	out := make([]string, len(in))
	for i := range in {
		out[i] = in[len(in)-1-i]
	}
	return out
}

func mergeSearchHistory(local, persistedNewestFirst []string) []string {
	if len(persistedNewestFirst) == 0 {
		return local
	}
	out := reverseStrings(persistedNewestFirst)
	seen := make(map[string]bool, len(out))
	for _, q := range out {
		seen[q] = true
	}
	for _, q := range local {
		if !seen[q] {
			out = append(out, q)
			seen[q] = true
		}
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out
}

func (m Model) finishSearchHistory(msg searchHistoryMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil && len(msg.history) > 0 {
		m.searchHistory = mergeSearchHistory(nil, msg.history)
		m.searchHistIdx = len(m.searchHistory)
	}
	return m, nil
}

func (m Model) finishSearchRecorded(msg searchRecordedMsg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (m Model) finishSavedSearches(msg savedSearchesMsg) (tea.Model, tea.Cmd) {
	m.savedLoaded = true
	if msg.err != nil {
		m.savedErr = "couldn't load saved searches — try :saved again"
		return m, nil
	}
	m.savedErr = ""
	m.savedSearches = msg.saved
	m.savedHistory = msg.history
	m.searchHistory = mergeSearchHistory(m.searchHistory, msg.history)
	m.searchHistIdx = len(m.searchHistory)
	m.clampSavedSelection()
	return m, nil
}

func (m Model) finishSearchSaved(msg searchSavedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't save search — try again", true)
		return m, m.toastCmd()
	}
	m.savedSearches = upsertSavedSearch(m.savedSearches, SavedSearchInfo{Name: msg.name, Query: msg.query})
	m.toastNow("Saved search: "+msg.name, false)
	return m, m.toastCmd()
}

func (m Model) finishSavedSearchDeleted(msg savedSearchDeletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't delete saved search — try again", true)
		return m, m.toastCmd()
	}
	for i, ss := range m.savedSearches {
		if ss.Name == msg.name {
			m.savedSearches = append(m.savedSearches[:i], m.savedSearches[i+1:]...)
			break
		}
	}
	m.clampSavedSelection()
	m.toastNow("Saved search deleted", false)
	return m, m.toastCmd()
}

func upsertSavedSearch(list []SavedSearchInfo, add SavedSearchInfo) []SavedSearchInfo {
	out := append([]SavedSearchInfo(nil), list...)
	replaced := false
	for i := range out {
		if out[i].Name == add.Name {
			out[i] = add
			replaced = true
			break
		}
	}
	if !replaced {
		out = append(out, add)
	}
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

type savedSearchRow struct {
	name  string
	query string
	saved bool
}

func (m Model) savedSearchRows() []savedSearchRow {
	rows := make([]savedSearchRow, 0, len(m.savedSearches)+len(m.savedHistory))
	for _, ss := range m.savedSearches {
		rows = append(rows, savedSearchRow{name: ss.Name, query: ss.Query, saved: true})
	}
	for _, q := range m.savedHistory {
		rows = append(rows, savedSearchRow{query: q})
	}
	return rows
}

func (m *Model) clampSavedSelection() {
	n := len(m.savedSearchRows())
	if n == 0 {
		m.savedSel = 0
		return
	}
	if m.savedSel >= n {
		m.savedSel = n - 1
	}
	if m.savedSel < 0 {
		m.savedSel = 0
	}
}

func (m Model) applySavedSearch(query string) (tea.Model, tea.Cmd) {
	query = strings.TrimSpace(query)
	if query == "" {
		return m, nil
	}
	m.modal = modalNone
	m.query = query
	m.searchInput.SetValue(query)
	m.searching = false
	m.selected = 0
	m.clampSelection()
	m.refreshPreview()
	if m.liveInbox() {
		return m, m.loadThreadsCmd(query)
	}
	return m, nil
}

func (m Model) updateSavedSearchesKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.modal = modalNone
	case "up", "k":
		if m.savedSel > 0 {
			m.savedSel--
		}
	case "down", "j":
		if m.savedSel < len(m.savedSearchRows())-1 {
			m.savedSel++
		}
	case "enter":
		rows := m.savedSearchRows()
		if len(rows) == 0 {
			return m, nil
		}
		m.clampSavedSelection()
		return m.applySavedSearch(rows[m.savedSel].query)
	case "d", "delete":
		rows := m.savedSearchRows()
		if len(rows) == 0 || !m.liveInbox() {
			return m, nil
		}
		m.clampSavedSelection()
		row := rows[m.savedSel]
		if !row.saved {
			m.toastNow("Recent searches can't be deleted", false)
			return m, m.toastCmd()
		}
		return m, m.deleteSavedSearchCmd(row.name)
	}
	return m, nil
}

func (m Model) savedSearchesModalView() string {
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
	b.WriteString(st.ModalTitle.Render("Saved searches"))
	b.WriteString("  " + st.Dim.Render("· saved queries & recent history") + "\n\n")
	rows := m.savedSearchRows()
	switch {
	case !m.liveInbox() && len(rows) == 0:
		b.WriteString(st.Dim.Render("Saved searches are stored in live sessions."))
	case !m.savedLoaded && m.savedErr == "":
		b.WriteString(st.Dim.Render("loading saved searches…"))
	case m.savedErr != "":
		b.WriteString(st.ErrorText.Render("! " + m.savedErr))
	case len(rows) == 0:
		b.WriteString(st.Dim.Render("No saved searches yet — search for something, then :save-search <name>."))
	default:
		m.clampSavedSelection()
		start := 0
		if m.savedSel >= maxRows {
			start = m.savedSel - maxRows + 1
		}
		if start+maxRows > len(rows) {
			start = len(rows) - maxRows
		}
		if start < 0 {
			start = 0
		}
		end := start + maxRows
		if end > len(rows) {
			end = len(rows)
		}
		if start > 0 {
			b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d above", start)) + "\n")
		}
		section := ""
		for i := start; i < end; i++ {
			row := rows[i]
			heading := ""
			if row.saved && section != "saved" {
				heading = "Saved"
				section = "saved"
			} else if !row.saved && section != "recent" {
				heading = "Recent"
				section = "recent"
			}
			if heading != "" {
				if i > start {
					b.WriteString("\n")
				}
				b.WriteString(st.FieldLabelOn.Render(heading) + "\n")
			}
			marker := "  "
			if i == m.savedSel {
				marker = st.FuchsiaText.Bold(true).Render("› ")
			}
			if row.saved {
				line := marker + st.SubjectSel.Render(row.name) + st.Dim.Render(" — "+row.query)
				b.WriteString(ansi.Truncate(line, inner, "…") + "\n")
			} else {
				line := marker + st.SubjectRead.Render(row.query)
				b.WriteString(ansi.Truncate(line, inner, "…") + "\n")
			}
		}
		if end < len(rows) {
			b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d below", len(rows)-end)) + "\n")
		}
	}
	b.WriteString("\n")
	hint := "esc close"
	if len(rows) > 0 {
		hint = "↑/↓ move · enter run · esc close"
		if len(m.savedSearches) > 0 {
			hint = "↑/↓ move · enter run · d delete saved · esc close"
		}
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}
