package tui

import "charm.land/bubbles/v2/key"

// KeyMap is the single source of truth for key bindings: handlers and the
// bubbles/help view both read from it.
type KeyMap struct {
	Up         key.Binding
	Down       key.Binding
	Top        key.Binding
	Bottom     key.Binding
	Open       key.Binding
	Back       key.Binding
	Compose    key.Binding
	Reply      key.Binding
	ReplyAll   key.Binding
	Forward    key.Binding
	NextUnread key.Binding
	ToggleRead key.Binding
	Search     key.Binding
	Command    key.Binding
	Help       key.Binding
	Quit       key.Binding
	Refresh    key.Binding
	Keys       key.Binding
	Retry      key.Binding
	Invite     key.Binding
	Quotes     key.Binding
	PrevMsg    key.Binding
	NextMsg    key.Binding
}

// DefaultKeyMap returns the vim-flavored bindings used across the inbox.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up:         key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:       key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Top:        key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g", "top")),
		Bottom:     key.NewBinding(key.WithKeys("G", "end"), key.WithHelp("G", "bottom")),
		Open:       key.NewBinding(key.WithKeys("enter", "l"), key.WithHelp("enter", "open")),
		Back:       key.NewBinding(key.WithKeys("esc", "h", "left"), key.WithHelp("esc", "back")),
		Compose:    key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "compose")),
		Reply:      key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reply")),
		ReplyAll:   key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "reply all")),
		Forward:    key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "forward")),
		NextUnread: key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "next unread")),
		ToggleRead: key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "unread")),
		Search:     key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		Command:    key.NewBinding(key.WithKeys(":"), key.WithHelp(":", "cmd")),
		Help:       key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:       key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
		Refresh:    key.NewBinding(key.WithKeys(":refresh"), key.WithHelp(":refresh", "sync mail from Resend")),
		Keys:       key.NewBinding(key.WithKeys(":keys"), key.WithHelp(":keys", "ssh keys on this account")),
		Retry:      key.NewBinding(key.WithKeys(":retry"), key.WithHelp(":retry", "resend failed mail")),
		Invite:     key.NewBinding(key.WithKeys(":invite"), key.WithHelp(":invite", "mint a 15-minute invite code")),
		Quotes:     key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "expand/collapse quoted text")),
		PrevMsg:    key.NewBinding(key.WithKeys("["), key.WithHelp("[", "previous message")),
		NextMsg:    key.NewBinding(key.WithKeys("]"), key.WithHelp("]", "next message")),
	}
}

// ShortHelp implements help.KeyMap for the one-line status bar.
func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Open, k.Compose, k.Reply, k.Search, k.Command, k.Help}
}

// FullHelp implements help.KeyMap for the ? overlay.
func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom, k.Open, k.Back},
		{k.Compose, k.Reply, k.ReplyAll, k.Forward, k.NextUnread, k.ToggleRead, k.Search, k.Command, k.Help, k.Quit},
		{k.Refresh, k.Retry, k.Keys, k.Invite, k.Quotes, k.PrevMsg, k.NextMsg},
	}
}

// PreviewHelp is the short help shown while the reading pane has focus.
func (k KeyMap) PreviewHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.PrevMsg, k.NextMsg, k.Reply, k.Back, k.Help}
}

type command struct {
	name string
	desc string
}

var commands = []command{
	{"compose", "write a new message"},
	{"refresh", "sync mail from Resend"},
	{"keys", "show SSH keys · add/remove/label"},
	{"recovery", "generate one-time recovery codes"},
	{"recover", "mint a recovery code for a user (owner)"},
	{"users", "list accounts and keys (owner)"},
	{"settings", "edit display name, signature, timezone, and theme"},
	{"activity", "show account security activity"},
	{"delete", "permanently delete your account"},
	{"retry", "resend the failed message in this thread"},
	{"invite", "mint a 15-minute invite code (owner)"},
	{"reply-all", "reply to everyone on the selected thread"},
	{"forward", "forward the selected thread"},
	{"block", "block the selected sender (or :block <address>)"},
	{"unblock", "unblock the selected sender (or :unblock <address>)"},
	{"spam", "mark the selected conversation as spam"},
	{"spam-view", "show or hide the spam filter"},
	{"not-spam", "restore the selected spam conversation to the inbox"},
	{"allow", "allow the selected sender (or :allow <address/domain>)"},
	{"unallow", "remove the selected sender from the allowlist"},
	{"rules", "show the allowlist and blocklist"},
	{"raw", "show headers and raw text of the selected message"},
	{"read-all", "mark every conversation read"},
	{"contacts", "show people you've exchanged mail with"},
	{"drafts", "open saved compose drafts"},
	{"help", "open the help menu"},
	{"q", "close this SSH session"},
	{"qa", "close this SSH session"},
}
