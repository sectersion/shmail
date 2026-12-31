package mail

import "testing"

func TestParseSearchQuery(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []SearchTerm
	}{
		{
			name:  "empty",
			query: "   ",
			want:  nil,
		},
		{
			name:  "free text tokens",
			query: "maya gmail",
			want:  []SearchTerm{{"text", "maya"}, {"text", "gmail"}},
		},
		{
			name:  "operators",
			query: "from:maya@chen.dev to:oliver subject:invite is:unread",
			want: []SearchTerm{
				{"from", "maya@chen.dev"},
				{"to", "oliver"},
				{"subject", "invite"},
				{"is", "unread"},
			},
		},
		{
			name:  "quoted value with spaces",
			query: `from:"Maya Chen" "ssh email"`,
			want:  []SearchTerm{{"from", "Maya Chen"}, {"text", "ssh email"}},
		},
		{
			name:  "dates",
			query: "after:2026-01-01 before:2026-02-01",
			want:  []SearchTerm{{"after", "2026-01-01"}, {"before", "2026-02-01"}},
		},
		{
			name:  "spam operators",
			query: "is:spam from:maya",
			want:  []SearchTerm{{"is", "spam"}, {"from", "maya"}},
		},
		{
			name:  "notspam operator",
			query: "is:notspam",
			want:  []SearchTerm{{"is", "notspam"}},
		},
		{
			name:  "unknown or invalid operators stay text",
			query: "foo:bar is:maybe before:yesterday",
			want:  []SearchTerm{{"text", "foo:bar"}, {"text", "is:maybe"}, {"text", "before:yesterday"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseSearchQuery(tc.query)
			if len(got) != len(tc.want) {
				t.Fatalf("ParseSearchQuery(%q) = %+v, want %+v", tc.query, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("term %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}
