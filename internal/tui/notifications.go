package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

func terminalTitle(total int) string {
	if total <= 0 {
		return "shmail · inbox"
	}
	return fmt.Sprintf("shmail · %d unread", total)
}

// mailNotifyCmd rings the terminal bell and sets the window title for new
// unread mail.
func mailNotifyCmd(total int) tea.Cmd {
	return tea.Raw("\x07\x1b]0;" + terminalTitle(total) + "\x07")
}

// terminalTitleCmd updates the window title without ringing the bell.
func terminalTitleCmd(total int) tea.Cmd {
	return tea.Raw("\x1b]0;" + terminalTitle(total) + "\x07")
}

// mailUnreadNotification updates the title and rings the bell when the inbox
// unread count grows after the first load. It returns nil when notifications
// are disabled or nothing changed.
func (m *Model) mailUnreadNotification(total int) tea.Cmd {
	if m.account.NotificationsOff {
		return nil
	}
	if !m.mailNotifyInit {
		m.mailNotifyInit = true
		m.mailUnreadTotal = total
		return terminalTitleCmd(total)
	}
	prev := m.mailUnreadTotal
	m.mailUnreadTotal = total
	switch {
	case total > prev:
		return mailNotifyCmd(total)
	case total != prev:
		return terminalTitleCmd(total)
	default:
		return nil
	}
}
