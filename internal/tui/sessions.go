package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type sessionsLoadedMsg struct {
	sessions []SessionInfo
	keys     []SSHKeyInfo
	err      error
}

type sessionRevokedMsg struct {
	id  string
	err error
}

func (m Model) sessionStore() (SessionStore, bool) {
	store, ok := m.inboxBackend.(SessionStore)
	return store, ok
}

func (m Model) loadSessionsCmd() tea.Cmd {
	store, ok := m.sessionStore()
	if !ok {
		return nil
	}
	backend := m.inboxBackend
	return func() tea.Msg {
		sessions, err := store.Sessions()
		if err != nil {
			return sessionsLoadedMsg{err: err}
		}
		var keys []SSHKeyInfo
		if backend != nil {
			if loaded, kerr := backend.Keys(); kerr == nil {
				keys = loaded
			}
		}
		return sessionsLoadedMsg{sessions: sessions, keys: keys}
	}
}

func (m Model) revokeSessionCmd(id string) tea.Cmd {
	store, ok := m.sessionStore()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return sessionRevokedMsg{id: id, err: store.RevokeSession(id)}
	}
}

func sortSessions(in []SessionInfo) []SessionInfo {
	out := append([]SessionInfo(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Current != out[j].Current {
			return out[i].Current
		}
		if !out[i].ConnectedAt.Equal(out[j].ConnectedAt) {
			return out[i].ConnectedAt.Before(out[j].ConnectedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *Model) clampSessionSelection() {
	if len(m.sessions) == 0 {
		m.sessionSel = 0
		return
	}
	if m.sessionSel >= len(m.sessions) {
		m.sessionSel = len(m.sessions) - 1
	}
	if m.sessionSel < 0 {
		m.sessionSel = 0
	}
}

func (m Model) finishSessionsLoaded(msg sessionsLoadedMsg) (tea.Model, tea.Cmd) {
	m.sessionsLoaded = true
	if msg.err != nil {
		m.sessionsErr = "couldn't load sessions — try :sessions again"
		return m, nil
	}
	m.sessionsErr = ""
	m.sessions = sortSessions(msg.sessions)
	m.sessionKeys = msg.keys
	m.clampSessionSelection()
	return m, nil
}

func (m Model) finishSessionRevoked(msg sessionRevokedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.toastNow("Couldn't disconnect session — try again", true)
		return m, m.toastCmd()
	}
	for i, s := range m.sessions {
		if s.ID == msg.id {
			m.sessions = append(m.sessions[:i], m.sessions[i+1:]...)
			break
		}
	}
	m.clampSessionSelection()
	m.toastNow("Session disconnected", false)
	m.sessionsLoaded = false
	if cmd := m.loadSessionsCmd(); cmd != nil {
		return m, tea.Batch(m.toastCmd(), cmd)
	}
	return m, m.toastCmd()
}

func (m Model) updateSessionsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.modal = modalNone
	case "up", "k":
		if m.sessionSel > 0 {
			m.sessionSel--
		}
	case "down", "j":
		if m.sessionSel < len(m.sessions)-1 {
			m.sessionSel++
		}
	case "r":
		m.sessionsLoaded = false
		m.sessionsErr = ""
		if cmd := m.loadSessionsCmd(); cmd != nil {
			return m, cmd
		}
		m.sessionsLoaded = true
	case "x", "d", "delete":
		if !m.liveInbox() || len(m.sessions) == 0 {
			return m, nil
		}
		if _, ok := m.sessionStore(); !ok {
			return m, nil
		}
		m.clampSessionSelection()
		s := m.sessions[m.sessionSel]
		if s.Current {
			m.toastNow("Can't disconnect your current session — close this SSH client instead", true)
			return m, m.toastCmd()
		}
		return m, m.revokeSessionCmd(s.ID)
	}
	return m, nil
}

func sessionDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}

func (m Model) sessionsModalView() string {
	st := m.styles
	w := 78
	if m.width-6 < w {
		w = m.width - 6
	}
	if w < 30 {
		w = 30
	}
	inner := w - 6
	loc := m.location()
	var b strings.Builder
	b.WriteString(st.ModalTitle.Render("Sessions & keys"))
	b.WriteString("  " + st.Dim.Render("· active SSH sessions and key usage") + "\n\n")
	switch {
	case !m.liveInbox() && len(m.sessions) == 0:
		b.WriteString(st.Dim.Render("Session details are stored in live sessions."))
	case !m.sessionsLoaded && m.sessionsErr == "":
		b.WriteString(st.Dim.Render("loading sessions…"))
	case m.sessionsErr != "":
		b.WriteString(st.ErrorText.Render("! " + m.sessionsErr))
	default:
		b.WriteString(st.FieldLabelOn.Render(fmt.Sprintf("Active sessions (%d)", len(m.sessions))) + "\n")
		if len(m.sessions) == 0 {
			b.WriteString("  " + st.Dim.Render("no active sessions") + "\n")
		} else {
			m.clampSessionSelection()
			maxSessions := (m.height - 20) / 2
			if maxSessions < 1 {
				maxSessions = 1
			}
			if maxSessions > 5 {
				maxSessions = 5
			}
			start := 0
			if m.sessionSel >= maxSessions {
				start = m.sessionSel - maxSessions + 1
			}
			if start+maxSessions > len(m.sessions) {
				start = len(m.sessions) - maxSessions
			}
			if start < 0 {
				start = 0
			}
			end := start + maxSessions
			if end > len(m.sessions) {
				end = len(m.sessions)
			}
			if start > 0 {
				b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d above", start)) + "\n")
			}
			for i := start; i < end; i++ {
				s := m.sessions[i]
				marker := "  "
				if i == m.sessionSel {
					marker = st.FuchsiaText.Bold(true).Render("› ")
				}
				status := "active now"
				if s.Idle {
					status = "idle " + sessionDuration(s.IdleFor)
				}
				if s.Current {
					status = "current · " + status
				}
				remote := s.Remote
				if remote == "" {
					remote = "-"
				}
				line1 := marker + st.SubjectSel.Render(status) + st.Dim.Render(" · "+remote)
				b.WriteString(ansi.Truncate(line1, inner, "…") + "\n")
				fp := s.Fingerprint
				if fp == "" {
					fp = "-"
				}
				detail := "    " + st.Dim.Render(ansi.Truncate(fp, 30, "…")) +
					st.Faint.Render(" · connected "+s.ConnectedAt.In(loc).Format("Jan 2, 15:04"))
				if s.Away != "" {
					detail += st.WarnText.Render(" · away: " + s.Away)
				}
				if s.Channel != "" {
					detail += st.Dim.Render(" · " + s.Channel)
				}
				b.WriteString(ansi.Truncate(detail, inner, "…") + "\n")
			}
			if end < len(m.sessions) {
				b.WriteString(st.Dim.Render(fmt.Sprintf("  … %d below", len(m.sessions)-end)) + "\n")
			}
		}
		b.WriteString("\n")
		b.WriteString(st.FieldLabelOn.Render("SSH keys") + "\n")
		if len(m.sessionKeys) == 0 {
			b.WriteString("  " + st.Dim.Render("no keys loaded — :keys to manage keys") + "\n")
		} else {
			for i, k := range m.sessionKeys {
				if i >= 4 {
					b.WriteString(st.Dim.Render(fmt.Sprintf("  … and %d more keys", len(m.sessionKeys)-4)) + "\n")
					break
				}
				label := k.Label
				if label == "" {
					label = fmt.Sprintf("key %d", i+1)
				}
				line := "  " + st.Bold.Render(label) + " " + st.Dim.Render(k.Type+" · "+k.Fingerprint)
				b.WriteString(ansi.Truncate(line, inner, "…") + "\n")
				note := "added " + k.Added.In(loc).Format("Jan 2, 2006")
				if k.Current {
					note += " · this session"
				}
				if !k.LastUsed.IsZero() {
					note += " · last used " + k.LastUsed.In(loc).Format("Jan 2, 15:04")
				}
				b.WriteString("    " + st.Faint.Render(ansi.Truncate(note, inner-4, "…")) + "\n")
			}
		}
	}
	b.WriteString("\n")
	hint := "esc close"
	if m.liveInbox() {
		hint = "↑/↓ move · x disconnect session · r refresh · esc close"
	}
	b.WriteString(st.ModalHint.Render(hint))
	return st.ModalBox.Width(w).Render(b.String())
}
