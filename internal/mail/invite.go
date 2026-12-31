package mail

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// InviteTTL is how long a minted invite code stays valid.
const InviteTTL = 15 * time.Minute

// inviteAlphabet is the unambiguous code alphabet: A-Z without I and O, plus
// 2-9. Its length is 32, so byte % 32 is unbiased.
const inviteAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// ErrInviteMalformed means a code does not match the SH-XXXX-XXXX format.
var ErrInviteMalformed = errors.New("malformed invite code")

var inviteRe = regexp.MustCompile(`^SH-[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}$`)

// NormalizeInviteCode trims and uppercases a code.
func NormalizeInviteCode(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

// ValidateInviteCode checks the SH-XXXX-XXXX format (unambiguous alphabet).
func ValidateInviteCode(code string) error {
	c := NormalizeInviteCode(code)
	if !inviteRe.MatchString(c) {
		return fmt.Errorf("%w: %q (format is SH-XXXX-XXXX)", ErrInviteMalformed, code)
	}
	return nil
}

// MintInviteCode generates a fresh SH-XXXX-XXXX code from r (crypto/rand when
// r is nil).
func MintInviteCode(r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", fmt.Errorf("mint invite code: %w", err)
	}
	out := make([]byte, 0, 11)
	out = append(out, 'S', 'H', '-')
	for i, b := range buf {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, inviteAlphabet[int(b)%len(inviteAlphabet)])
	}
	return string(out), nil
}
