package tui

import "charm.land/bubbles/v2/key"

// KeyMap is the single source of truth for key bindings: handlers and the
// bubbles/help view both read from it.
type KeyMap struct {
	Up          key.Binding
	Down        key.Binding
	Top         key.Binding
	Bottom      key.Binding
	Open        key.Binding
	Back        key.Binding
	Compose     key.Binding
	Reply       key.Binding
	ReplyAll    key.Binding
	Forward     key.Binding
	Delete      key.Binding
	NextUnread  key.Binding
	FirstUnread key.Binding
	ToggleRead  key.Binding
	Search      key.Binding
	Command     key.Binding
	Help        key.Binding
	Quit        key.Binding
	Refresh     key.Binding
	Keys        key.Binding
	Retry       key.Binding
	Invite      key.Binding
	Quotes      key.Binding
	PrevMsg     key.Binding
	NextMsg     key.Binding
}

// DefaultKeyMap returns the vim-flavored bindings used across the inbox.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up:          key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:        key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Top:         key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g", "top")),
		Bottom:      key.NewBinding(key.WithKeys("G", "end"), key.WithHelp("G", "bottom")),
		Open:        key.NewBinding(key.WithKeys("enter", "l"), key.WithHelp("enter", "open")),
		Back:        key.NewBinding(key.WithKeys("esc", "h", "left"), key.WithHelp("esc", "back")),
		Compose:     key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "compose")),
		Reply:       key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reply")),
		ReplyAll:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "reply all")),
		Forward:     key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "forward")),
		Delete:      key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete")),
		NextUnread:  key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "next unread")),
		FirstUnread: key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "first unread")),
		ToggleRead:  key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "unread")),
		Search:      key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		Command:     key.NewBinding(key.WithKeys(":"), key.WithHelp(":", "cmd")),
		Help:        key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:        key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
		Refresh:     key.NewBinding(key.WithKeys(":refresh"), key.WithHelp(":refresh", "sync mail from Resend")),
		Keys:        key.NewBinding(key.WithKeys(":keys"), key.WithHelp(":keys", "ssh keys on this account")),
		Retry:       key.NewBinding(key.WithKeys(":retry"), key.WithHelp(":retry", "resend failed mail")),
		Invite:      key.NewBinding(key.WithKeys(":invite"), key.WithHelp(":invite", "mint a 15-minute invite code")),
		Quotes:      key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "quoted text")),
		PrevMsg:     key.NewBinding(key.WithKeys("["), key.WithHelp("[", "previous message")),
		NextMsg:     key.NewBinding(key.WithKeys("]"), key.WithHelp("]", "next message")),
	}
}

// ShortHelp implements help.KeyMap for the one-line status bar.
func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Open, k.Compose, k.Reply, k.Search, k.Command, k.Help}
}

// FullHelp implements help.KeyMap for the ? overlay.
func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Open, k.Back, k.Compose, k.Reply, k.ReplyAll, k.Forward},
		{k.Delete, k.PrevMsg, k.NextMsg, k.ToggleRead, k.Quotes, k.Search, k.Command, k.Help, k.Quit},
	}
}

// PreviewHelp is the short help shown while the reading pane has focus.
func (k KeyMap) PreviewHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.PrevMsg, k.NextMsg, k.ToggleRead, k.Reply, k.Back, k.Help}
}

type command struct {
	name    string
	desc    string
	primary bool
}

// commands holds every palette command. Only primary commands appear before
// the user types; filtering searches the full list so secondary tools stay
// one keystroke away without crowding the default palette.
var commands = []command{
	{"compose", "write a new message", true},
	{"refresh", "sync mail from Resend", true},
	{"keys", "SSH keys · add/remove/label", true},
	{"irc", "open the built-in IRC chat", true},
	{"drafts", "open saved drafts", true},
	{"settings", "profile, timezone, theme", true},
	{"help", "keyboard shortcuts", true},
	{"q", "close this SSH session", true},
	{"reply-all", "reply to everyone", false},
	{"forward", "forward selected thread", false},
	{"delete-thread", "delete selected conversation", false},
	{"recovery", "generate recovery codes", false},
	{"recover", "mint a recovery code (owner)", false},
	{"users", "list accounts and keys (owner)", false},
	{"activity", "account security activity", false},
	{"delete", "permanently delete your account", false},
	{"retry", "resend failed mail", false},
	{"invite", "mint a 15-min invite (owner)", false},
	{"block", "block selected sender", false},
	{"unblock", "unblock selected sender", false},
	{"spam", "mark conversation as spam", false},
	{"spam-view", "review spam (restore/delete/train)", false},
	{"not-spam", "restore spam to inbox", false},
	{"allow", "allow selected sender", false},
	{"unallow", "remove sender from allowlist", false},
	{"rules", "manage allow/block lists", false},
	{"raw", "show headers and raw text", false},
	{"read-all", "mark everything read", false},
	{"contacts", "people you've mailed", false},
	{"saved", "saved searches and history", false},
	{"templates", "compose templates", false},
	{"sessions", "active SSH sessions", false},
}
