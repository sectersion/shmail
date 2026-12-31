package mail

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrAddressInvalid means an email address or address list entry is malformed.
var ErrAddressInvalid = errors.New("invalid email address")

// Address is a parsed mailbox: an optional display name and an addr-spec.
type Address struct {
	Name string
	Addr string
}

var addrRe = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$")

// NormalizeAddress trims whitespace and lowercases the whole address. shmail
// treats addresses case-insensitively (usernames are lowercase).
func NormalizeAddress(addr string) string {
	return strings.ToLower(strings.TrimSpace(addr))
}

// ValidateAddress checks that addr is a plain addr-spec (no display name, no
// angle brackets, no whitespace or control characters).
func ValidateAddress(addr string) error {
	a := strings.TrimSpace(addr)
	if a == "" || len(a) > 254 || !addrRe.MatchString(a) {
		return fmt.Errorf("%w: %q", ErrAddressInvalid, addr)
	}
	at := strings.LastIndex(a, "@")
	local := a[:at]
	if len(local) > 64 || strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return fmt.Errorf("%w: %q", ErrAddressInvalid, addr)
	}
	return nil
}

// ParseAddress parses "addr@example.com", "<addr@example.com>", or
// "Display Name <addr@example.com>" (display names may be quoted).
func ParseAddress(in string) (Address, error) {
	s := strings.TrimSpace(in)
	if s == "" {
		return Address{}, fmt.Errorf("%w: empty", ErrAddressInvalid)
	}

	if lt := strings.LastIndex(s, "<"); lt >= 0 {
		if !strings.HasSuffix(s, ">") {
			return Address{}, fmt.Errorf("%w: %q", ErrAddressInvalid, in)
		}
		namePart := strings.TrimSpace(s[:lt])
		addrPart := strings.TrimSpace(s[lt+1 : len(s)-1])
		if strings.ContainsAny(addrPart, "<>") {
			return Address{}, fmt.Errorf("%w: %q", ErrAddressInvalid, in)
		}
		if err := ValidateAddress(addrPart); err != nil {
			return Address{}, err
		}
		return Address{Name: unquoteName(namePart), Addr: addrPart}, nil
	}
	if strings.ContainsAny(s, "<>") {
		return Address{}, fmt.Errorf("%w: %q", ErrAddressInvalid, in)
	}
	if err := ValidateAddress(s); err != nil {
		return Address{}, err
	}
	return Address{Addr: s}, nil
}

func unquoteName(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
				i++
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	return s
}

// FormatAddress renders a mailbox as "Name <addr>" (quoting the name when it
// contains specials) or just "addr" when the name is empty.
func FormatAddress(name, addr string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return addr
	}
	if strings.ContainsAny(name, `()<>[]:;@\,."`) {
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
	}
	return name + " <" + addr + ">"
}

// SplitAddressList parses a comma-separated address header value, respecting
// quoted display names and angle brackets.
func SplitAddressList(in string) ([]Address, error) {
	s := strings.TrimSpace(in)
	if s == "" {
		return nil, nil
	}
	var (
		out      []Address
		cur      strings.Builder
		inQuote  bool
		escaped  bool
		angleDep int
	)
	flush := func() error {
		part := strings.TrimSpace(cur.String())
		cur.Reset()
		if part == "" {
			return nil
		}
		a, err := ParseAddress(part)
		if err != nil {
			return err
		}
		out = append(out, a)
		return nil
	}
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && inQuote:
			cur.WriteRune(r)
			escaped = true
		case r == '"':
			inQuote = !inQuote
			cur.WriteRune(r)
		case inQuote:
			cur.WriteRune(r)
		case r == '<':
			angleDep++
			cur.WriteRune(r)
		case r == '>':
			if angleDep > 0 {
				angleDep--
			}
			cur.WriteRune(r)
		case r == ',' && angleDep == 0:
			if err := flush(); err != nil {
				return nil, err
			}
		default:
			cur.WriteRune(r)
		}
	}
	if inQuote || angleDep != 0 {
		return nil, fmt.Errorf("%w: unterminated quote or angle bracket in %q", ErrAddressInvalid, in)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return out, nil
}
