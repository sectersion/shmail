package mail

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestUsername(t *testing.T) {
	if got := NormalizeUsername("  Oliver "); got != "oliver" {
		t.Errorf("NormalizeUsername = %q", got)
	}

	valid := []string{"oliver", "oliver2", "a.b_c-1", "abc", "maya.chen", "0liver"}
	for _, name := range valid {
		if err := ValidateUsername(name); err != nil {
			t.Errorf("ValidateUsername(%q) = %v, want nil", name, err)
		}
	}

	invalid := []string{"", "ab", "-oliver", ".oliver", "_oliver", "oliver!", "ol iver", "oliver@", strings.Repeat("a", 31), "olivér"}
	for _, name := range invalid {
		err := ValidateUsername(name)
		if !errors.Is(err, ErrUsernameInvalid) {
			t.Errorf("ValidateUsername(%q) = %v, want ErrUsernameInvalid", name, err)
		}
	}

	reserved := []string{"register", "recover", "who", "status", "help", "finger", "whois", "admin", "postmaster", "abuse", "root", "mail", "shmail", "support", "security", "billing", "hostmaster", "webmaster", "daemon", "system", "mailer-daemon", "noreply", "no-reply", "www", "api", "Register", " ADMIN "}
	for _, name := range reserved {
		err := ValidateUsername(name)
		if !errors.Is(err, ErrUsernameReserved) {
			t.Errorf("ValidateUsername(%q) = %v, want ErrUsernameReserved", name, err)
		}
		if !IsReservedUsername(name) {
			t.Errorf("IsReservedUsername(%q) = false", name)
		}
	}
	if IsReservedUsername("oliver") {
		t.Error("oliver should not be reserved")
	}
}

func TestValidateAddress(t *testing.T) {
	valid := []string{
		"oliver@shmail.vaultless.dev",
		"maya@chen.dev",
		"a.b+c@sub.domain.co",
		"UPPER@Example.COM",
		"x@a.b",
	}
	for _, addr := range valid {
		if err := ValidateAddress(addr); err != nil {
			t.Errorf("ValidateAddress(%q) = %v, want nil", addr, err)
		}
	}
	invalid := []string{
		"", "no-at", "a@b", "a@b.", "@b.com", "a@.com", "a b@c.com", "a@@b.com",
		"a..b@c.com", ".a@b.com", "a.@b.com", "<a@b.com>", "Maya <a@b.com>",
		"a@-b.com", "a@b-.com", "a@b..com",
	}
	for _, addr := range invalid {
		if err := ValidateAddress(addr); !errors.Is(err, ErrAddressInvalid) {
			t.Errorf("ValidateAddress(%q) = %v, want ErrAddressInvalid", addr, err)
		}
	}
	if got := NormalizeAddress("  Oliver@Shmail.Vaultless.Dev "); got != "oliver@shmail.vaultless.dev" {
		t.Errorf("NormalizeAddress = %q", got)
	}
}

func TestParseAddress(t *testing.T) {
	tests := []struct {
		in       string
		wantName string
		wantAddr string
		wantErr  bool
	}{
		{"maya@chen.dev", "", "maya@chen.dev", false},
		{"<maya@chen.dev>", "", "maya@chen.dev", false},
		{"Maya Chen <maya@chen.dev>", "Maya Chen", "maya@chen.dev", false},
		{`"Chen, Maya" <maya@chen.dev>`, "Chen, Maya", "maya@chen.dev", false},
		{`"Maya \"M\" Chen" <maya@chen.dev>`, `Maya "M" Chen`, "maya@chen.dev", false},
		{"  Maya Chen   <maya@chen.dev>  ", "Maya Chen", "maya@chen.dev", false},
		{"Maya Chen", "", "", true},
		{"Maya <bad>", "", "", true},
		{"Maya <maya@chen.dev", "", "", true},
		{"Maya maya@chen.dev>", "", "", true},
		{"", "", "", true},
		{"Maya <maya@chen.dev> extra", "", "", true},
	}
	for _, tc := range tests {
		got, err := ParseAddress(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseAddress(%q) = %+v, want error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseAddress(%q) error: %v", tc.in, err)
			continue
		}
		if got.Name != tc.wantName || got.Addr != tc.wantAddr {
			t.Errorf("ParseAddress(%q) = %+v, want name=%q addr=%q", tc.in, got, tc.wantName, tc.wantAddr)
		}
	}
}

func TestFormatAddress(t *testing.T) {
	tests := []struct {
		name, addr, want string
	}{
		{"", "a@b.com", "a@b.com"},
		{"Maya Chen", "maya@chen.dev", "Maya Chen <maya@chen.dev>"},
		{"Chen, Maya", "maya@chen.dev", `"Chen, Maya" <maya@chen.dev>`},
		{`Maya "M" Chen`, "maya@chen.dev", `"Maya \"M\" Chen" <maya@chen.dev>`},
	}
	for _, tc := range tests {
		if got := FormatAddress(tc.name, tc.addr); got != tc.want {
			t.Errorf("FormatAddress(%q, %q) = %q, want %q", tc.name, tc.addr, got, tc.want)
		}
		parsed, err := ParseAddress(tc.want)
		if err != nil {
			t.Errorf("ParseAddress(FormatAddress(%q, %q)) error: %v", tc.name, tc.addr, err)
			continue
		}
		if parsed.Name != tc.name || parsed.Addr != tc.addr {
			t.Errorf("round trip (%q, %q) = %+v", tc.name, tc.addr, parsed)
		}
	}
}

func TestFormatAddressSanitizesDisplayName(t *testing.T) {
	got := FormatAddress("Maya\r\nBcc: evil@example.com", "maya@chen.dev")
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("FormatAddress = %q, want single-line", got)
	}
	if got != `"Maya Bcc: evil@example.com" <maya@chen.dev>` {
		t.Fatalf("FormatAddress = %q", got)
	}
}

func TestSplitAddressList(t *testing.T) {
	list, err := SplitAddressList("maya@chen.dev, Maya Chen <maya@chen.dev>, \"Chen, Maya\" <m2@chen.dev>")
	if err != nil {
		t.Fatalf("SplitAddressList: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(list), list)
	}
	if list[2].Name != "Chen, Maya" || list[2].Addr != "m2@chen.dev" {
		t.Errorf("third = %+v", list[2])
	}

	if list, err := SplitAddressList("   "); err != nil || len(list) != 0 {
		t.Errorf("empty list = %v, %v", list, err)
	}
	for _, bad := range []string{"a@b.com, nope", `"unterminated <a@b.com>`, "a@b.com, <c@d.com"} {
		if _, err := SplitAddressList(bad); err == nil {
			t.Errorf("SplitAddressList(%q) expected error", bad)
		}
	}
}

func TestInviteCodes(t *testing.T) {
	if InviteTTL.Minutes() != 15 {
		t.Errorf("InviteTTL = %v, want 15m", InviteTTL)
	}
	for _, ok := range []string{"SH-7K2Q-9FMA", "sh-7k2q-9fma", "  SH-ZZZZ-2222  ", "SH-EXPD-2345"} {
		if err := ValidateInviteCode(ok); err != nil {
			t.Errorf("ValidateInviteCode(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "SH-7K2Q", "SH-7K2Q-9FM", "XX-7K2Q-9FMA", "SH-7K2Q-9FMI", "SH-7K2Q-9FM0", "SH-7K2Q-9FM1", "SH7K2Q9FMA"} {
		if err := ValidateInviteCode(bad); !errors.Is(err, ErrInviteMalformed) {
			t.Errorf("ValidateInviteCode(%q) = %v, want ErrInviteMalformed", bad, err)
		}
	}
	if got := NormalizeInviteCode(" sh-7k2q-9fma "); got != "SH-7K2Q-9FMA" {
		t.Errorf("NormalizeInviteCode = %q", got)
	}

	// bytes 0..7 map to alphabet indices 0..7 -> A B C D E F G H
	code, err := MintInviteCode(bytes.NewReader([]byte{0, 1, 2, 3, 4, 5, 6, 7}))
	if err != nil {
		t.Fatalf("MintInviteCode: %v", err)
	}
	if code != "SH-ABCD-EFGH" {
		t.Errorf("MintInviteCode = %q, want SH-ABCD-EFGH", code)
	}
	if err := ValidateInviteCode(code); err != nil {
		t.Errorf("minted code invalid: %v", err)
	}
	if _, err := MintInviteCode(bytes.NewReader([]byte{1, 2})); err == nil {
		t.Error("MintInviteCode should fail on short reader")
	}

	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c, err := MintInviteCode(nil)
		if err != nil {
			t.Fatalf("MintInviteCode: %v", err)
		}
		if err := ValidateInviteCode(c); err != nil {
			t.Fatalf("minted %q invalid: %v", c, err)
		}
		seen[c] = true
	}
	if len(seen) < 195 {
		t.Errorf("minted codes not random enough: %d unique of 200", len(seen))
	}
}

func TestSubjectNormalization(t *testing.T) {
	tests := []struct {
		in, trim, norm string
	}{
		{"Re: hello", "hello", "hello"},
		{"RE: Fwd: Re[2]: Hello World", "Hello World", "hello world"},
		{"Fw: x", "x", "x"},
		{"Aw: test", "test", "test"},
		{"Sv: test", "test", "test"},
		{"hello: world", "hello: world", "hello: world"},
		{"  Re:   spaced   out  ", "spaced   out", "spaced out"},
		{"", "", ""},
	}
	for _, tc := range tests {
		if got := TrimSubjectPrefixes(tc.in); got != tc.trim {
			t.Errorf("TrimSubjectPrefixes(%q) = %q, want %q", tc.in, got, tc.trim)
		}
		if got := NormalizeSubject(tc.in); got != tc.norm {
			t.Errorf("NormalizeSubject(%q) = %q, want %q", tc.in, got, tc.norm)
		}
	}
}

func TestSanitizeText(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain", "hello world", "hello world"},
		{"ansi color", "\x1b[31mred\x1b[0m and \x1b[1;38;2;255;0;0mbold\x1b[m", "red and bold"},
		{"osc hyperlink bel", "\x1b]8;;https://example.com\x07link\x1b]8;;\x07", "link"},
		{"osc title st", "\x1b]0;title\x1b\\ok", "ok"},
		{"clear screen", "\x1b[2J\x1b[Hclear", "clear"},
		{"crlf and cr", "a\r\nb\rc", "a\nb\nc"},
		{"tab kept", "a\tb", "a\tb"},
		{"controls dropped", "bell\x07 null\x00 del\x7f", "bell null del"},
		{"c1 dropped", "a\u0085b", "ab"},
		{"bidi dropped", "\u202eabc\u202c", "abc"},
		{"line separators", "a\u2028b\u2029c", "a\nb\nc"},
		{"esc at end", "abc\x1b", "abc"},
		{"two byte escape", "\x1bcX", "X"},
		{"charset designator", "\x1b(BX", "X"},
		{"unterminated csi", "abc\x1b[31", "abc"},
		{"unterminated osc", "abc\x1b]0;title", "abc"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeText(tc.in); got != tc.want {
				t.Errorf("SanitizeText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSanitizeHeader(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain", "hello world", "hello world"},
		{"folding whitespace", "hello\n\t  world", "hello world"},
		{"control and ansi stripped", "a\x07 \x1b[31mred\x1b[0m", "a red"},
		{"bidi stripped", "safe\u202etext", "safetext"},
		{"empty", " \n\t ", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeHeader(tc.in); got != tc.want {
				t.Errorf("SanitizeHeader(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSnippet(t *testing.T) {
	body := "Hey there,\n\n  this   is\n> quoted line\n> another\n  the message.\n"
	if got := Snippet(body, 120); got != "Hey there, this is the message." {
		t.Errorf("Snippet = %q", got)
	}
	if got := Snippet("abcdefghij", 4); got != "abcd…" {
		t.Errorf("Snippet truncate = %q", got)
	}
	if got := Snippet(strings.Repeat("x", 300), 0); len([]rune(got)) != 121 {
		t.Errorf("Snippet default max length = %d, want 121", len([]rune(got)))
	}
	if got := Snippet("> only quote\n", 20); got != "" {
		t.Errorf("Snippet quote-only = %q", got)
	}
}
