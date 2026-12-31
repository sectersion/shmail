package sshserver

import (
	"bytes"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func TestNewlineWriter(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "no newline", in: "\x1b[2Jhello", want: "\x1b[2Jhello"},
		{name: "bare LF becomes cursor down", in: "a\nb", want: "a\x1b[1Bb"},
		{name: "CRLF keeps its CR", in: "a\r\nb", want: "a\r\x1b[1Bb"},
		{name: "multiple newlines", in: "\n\nx\n", want: "\x1b[1B\x1b[1Bx\x1b[1B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			n, err := newlineWriter{w: &out}.Write([]byte(tt.in))
			if err != nil {
				t.Fatalf("Write error: %v", err)
			}
			if n != len(tt.in) {
				t.Fatalf("Write returned %d, want %d", n, len(tt.in))
			}
			if got := out.String(); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSessionColorProfile(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want colorprofile.Profile
	}{
		{"windows terminal over ssh", []string{"TERM=xterm-256color"}, colorprofile.TrueColor},
		{"colorterm truecolor", []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, colorprofile.TrueColor},
		{"kitty", []string{"TERM=xterm-kitty"}, colorprofile.TrueColor},
		{"dumb terminal", []string{"TERM=dumb"}, colorprofile.NoTTY},
		{"no color wins", []string{"TERM=xterm-256color", "NO_COLOR=1"}, colorprofile.ASCII},
		{"screen stays 256", []string{"TERM=screen-256color"}, colorprofile.ANSI256},
		{"tmux stays 256", []string{"TERM=tmux-256color"}, colorprofile.ANSI256},
		{"plain vt100 stays ansi", []string{"TERM=vt100"}, colorprofile.ANSI},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sessionColorProfile(tt.env); got != tt.want {
				t.Fatalf("sessionColorProfile(%v) = %v, want %v", tt.env, got, tt.want)
			}
		})
	}
}
