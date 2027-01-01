// Command uilab runs the shmail TUI lab: real Bubble Tea / Bubbles
// components over fake data, with no server or database behind it.
//
//	go run ./cmd/uilab                      # interactive inbox
//	go run ./cmd/uilab -state register      # jump to the register wizard
//	go run ./cmd/uilab -dump -state compose # print one frame and exit
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sectersion/shmail/internal/tui"
)

var states = []string{
	"inbox", "preview", "help", "keys", "keys-add", "recovery", "users", "settings", "activity", "delete",
	"invite", "command", "command-empty", "compose", "reply", "search", "disconnected",
	"chat", "chat-info", "chat-directory", "chat-search", "chat-export",
	"register", "register-user", "register-done",
}

func main() {
	state := flag.String("state", "inbox", "starting screen: "+strings.Join(states, ", "))
	dump := flag.Bool("dump", false, "render one frame to stdout and exit")
	w := flag.Int("w", 120, "frame width for -dump")
	h := flag.Int("h", 34, "frame height for -dump")
	light := flag.Bool("light", false, "use the light-terminal palette")
	list := flag.Bool("states", false, "list the available -state values")
	flag.Parse()

	if *list {
		for _, s := range states {
			fmt.Println(s)
		}
		return
	}

	m := tui.NewLab()
	if *light {
		nm, _ := m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
		m = nm.(tui.Model)
	}
	nm, _ := m.Update(tea.WindowSizeMsg{Width: *w, Height: *h})
	m = nm.(tui.Model)

	if *dump {
		out, err := renderState(m, *state)
		if err != nil {
			fmt.Fprintln(os.Stderr, "uilab:", err)
			os.Exit(1)
		}
		fmt.Println(out)
		return
	}

	m, cmd := goToState(m, *state)
	_ = cmd
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "uilab:", err)
		os.Exit(1)
	}
}

func goToState(m tui.Model, state string) (tui.Model, tea.Cmd) {
	return feed(m, stateKeys(state)...)
}

func renderState(m tui.Model, state string) (string, error) {
	for _, s := range states {
		if s == state {
			nm, cmd := goToState(m, state)
			nm = settle(nm, cmd)
			return nm.View().Content, nil
		}
	}
	return "", fmt.Errorf("unknown state %q (try -states)", state)
}

func stateKeys(state string) []string {
	switch state {
	case "inbox":
		return nil
	case "preview":
		return []string{"enter"}
	case "help":
		return []string{"?"}
	case "keys":
		return []string{":", "k", "e", "y", "s", "enter"}
	case "keys-add":
		return []string{":", "k", "e", "y", "s", " ", "a", "d", "d", "enter"}
	case "recovery":
		return []string{":", "r", "e", "c", "o", "v", "e", "r", "y", "enter"}
	case "users":
		return []string{":", "u", "s", "e", "r", "s", "enter"}
	case "settings":
		return []string{":", "s", "e", "t", "t", "i", "n", "g", "s", "enter"}
	case "activity":
		return []string{":", "a", "c", "t", "i", "v", "i", "t", "y", "enter"}
	case "delete":
		return []string{":", "d", "e", "l", "e", "t", "e", "enter"}
	case "invite":
		return []string{":", "i", "n", "v", "i", "t", "e", "enter"}
	case "command":
		return []string{":", "r", "e"}
	case "command-empty":
		return []string{":"}
	case "compose":
		return []string{"c"}
	case "reply":
		return []string{"r"}
	case "search":
		return []string{"/", "m", "a", "y", "a"}
	case "chat":
		return []string{":", "i", "r", "c", "enter", "@settle"}
	case "chat-info":
		return []string{":", "i", "r", "c", "enter", "@settle", "/", "i", "n", "f", "o", "enter", "@settle"}
	case "chat-directory":
		return []string{":", "i", "r", "c", "enter", "@settle", "/", "l", "i", "s", "t", "enter", "@settle"}
	case "chat-search":
		return []string{":", "i", "r", "c", "enter", "@settle", "/", "s", "e", "a", "r", "c", "h", " ", "T", "U", "I", "enter", "@settle"}
	case "chat-export":
		return []string{":", "i", "r", "c", "enter", "@settle", "/", "e", "x", "p", "o", "r", "t", "enter", "@settle"}
	case "disconnected":
		return []string{"q"}
	case "register":
		return []string{"@register"}
	case "register-user":
		return []string{"@register", "S", "H", "-", "7", "K", "2", "Q", "-", "9", "F", "M", "A", "enter", "@settle"}
	case "register-done":
		return []string{"@register", "S", "H", "-", "7", "K", "2", "Q", "-", "9", "F", "M", "A", "enter", "@settle", "o", "l", "i", "v", "e", "r", "2", "enter", "@settle"}
	}
	return nil
}

// feed replays keys (or "@register") through Update, settling timed commands
// between keys so spinners and simulated network calls resolve.
func feed(m tui.Model, keys ...string) (tui.Model, tea.Cmd) {
	var last tea.Cmd
	for _, k := range keys {
		if k == "@register" {
			last = m.StartRegister()
			continue
		}
		if k == "@settle" {
			m = settle(m, last)
			last = nil
			continue
		}
		nm, cmd := m.Update(tui.Key(k))
		m = nm.(tui.Model)
		last = cmd
	}
	return m, last
}

// settle runs commands until none are pending, skipping animation ticks.
// Batches can nest, so commands are walked recursively.
func settle(m tui.Model, cmd tea.Cmd) tui.Model {
	var run func(c tea.Cmd, depth int) tui.Model
	run = func(c tea.Cmd, depth int) tui.Model {
		if c == nil || depth > 16 {
			return m
		}
		msg, ok := runCmd(c)
		if !ok || msg == nil {
			return m
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				m = run(sub, depth+1)
			}
			return m
		}
		switch msg.(type) {
		case spinner.TickMsg, tea.QuitMsg:
			return m
		}
		nm, next := m.Update(msg)
		m = nm.(tui.Model)
		return run(next, depth+1)
	}
	return run(cmd, 0)
}

// runCmd runs a command, abandoning timer-backed commands instead of
// blocking the lab on animation ticks or toast expiries.
func runCmd(c tea.Cmd) (tea.Msg, bool) {
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case msg := <-ch:
		return msg, true
	case <-time.After(150 * time.Millisecond):
		return nil, false
	}
}
