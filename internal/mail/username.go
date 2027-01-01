// Package mail holds shmail's mail primitives: username and address
// validation, invite code format, subject normalization, and inbound text
// sanitizing. It has no dependencies on the database, SSH, or TUI layers.
package mail

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Username length bounds.
const (
	MinUsernameLen = 3
	MaxUsernameLen = 30
)

var (
	// ErrUsernameInvalid means the name breaks the format rules.
	ErrUsernameInvalid = errors.New("invalid username")
	// ErrUsernameReserved means the name is on the reserved list.
	ErrUsernameReserved = errors.New("reserved username")
)

var usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,29}$`)

// reservedUsernames can never be claimed: they are infrastructure names,
// role addresses, or the signup entry point itself.
var reservedUsernames = map[string]struct{}{
	"register":      {},
	"recover":       {},
	"who":           {},
	"finger":        {},
	"whois":         {},
	"status":        {},
	"help":          {},
	"admin":         {},
	"postmaster":    {},
	"abuse":         {},
	"root":          {},
	"mail":          {},
	"shmail":        {},
	"support":       {},
	"security":      {},
	"billing":       {},
	"hostmaster":    {},
	"webmaster":     {},
	"daemon":        {},
	"system":        {},
	"mailer-daemon": {},
	"noreply":       {},
	"no-reply":      {},
	"www":           {},
	"api":           {},
}

// NormalizeUsername trims and lowercases a username.
func NormalizeUsername(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// IsReservedUsername reports whether the name is reserved.
func IsReservedUsername(name string) bool {
	_, ok := reservedUsernames[NormalizeUsername(name)]
	return ok
}

// ValidateUsername checks the format rules (3-30 chars of a-z, 0-9, dot,
// underscore, hyphen, starting with a letter or digit) and the reserved list.
// It normalizes the input before checking.
func ValidateUsername(name string) error {
	n := NormalizeUsername(name)
	if !usernameRe.MatchString(n) {
		return fmt.Errorf("%w: must be 3-30 characters of a-z, 0-9, . _ -, starting with a letter or digit", ErrUsernameInvalid)
	}
	if IsReservedUsername(n) {
		return fmt.Errorf("%w: %q is reserved", ErrUsernameReserved, n)
	}
	return nil
}
