package sshserver

import (
	"bytes"
	"testing"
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
