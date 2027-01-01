package store

import (
	"strings"
	"testing"
)

func FuzzNormalizeChatChannelName(f *testing.F) {
	for _, seed := range []string{
		"", "#", "#a", "General", " #dev-1 ", "#has space", "#-bad",
		strings.Repeat("x", 100), "#ümlaut", "#a\tb", "#a\nb",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		name, err := NormalizeChatChannelName(raw)
		if err != nil {
			return
		}
		if !strings.HasPrefix(name, "#") || len(name) < 2 {
			t.Fatalf("normalized name invalid: %q", name)
		}
		if name != strings.ToLower(name) || strings.ContainsAny(name, " \t\n\r") {
			t.Fatalf("normalized name not canonical: %q", name)
		}
		again, err := NormalizeChatChannelName(name)
		if err != nil || again != name {
			t.Fatalf("normalize not idempotent: %q -> %q, %v", name, again, err)
		}
	})
}
