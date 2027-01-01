package mail

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Recovery code format: three groups of four unambiguous characters, e.g.
// K7QM-2XPA-9RTF. That is 60 bits of entropy, enough for a one-time code.
const recoveryCodeLen = 12

// ErrRecoveryMalformed means a code does not match the XXXX-XXXX-XXXX format.
var ErrRecoveryMalformed = errors.New("malformed recovery code")

var recoveryRe = regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}$`)

// NormalizeRecoveryCode uppercases a code, removes whitespace and hyphens, and
// regroups it as XXXX-XXXX-XXXX when it has twelve characters. Input that does
// not reduce to twelve characters is returned cleaned but ungrouped so
// ValidateRecoveryCode rejects it.
func NormalizeRecoveryCode(s string) string {
	cleaned := strings.ToUpper(strings.Join(strings.Fields(s), ""))
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	if len(cleaned) == recoveryCodeLen {
		return cleaned[0:4] + "-" + cleaned[4:8] + "-" + cleaned[8:12]
	}
	return cleaned
}

// ValidateRecoveryCode checks the XXXX-XXXX-XXXX format.
func ValidateRecoveryCode(code string) error {
	c := NormalizeRecoveryCode(code)
	if !recoveryRe.MatchString(c) {
		return fmt.Errorf("%w: %q (format is XXXX-XXXX-XXXX)", ErrRecoveryMalformed, code)
	}
	return nil
}

// MintRecoveryCode generates a fresh one-time recovery code from r
// (crypto/rand when r is nil).
func MintRecoveryCode(r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	buf := make([]byte, recoveryCodeLen)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", fmt.Errorf("mint recovery code: %w", err)
	}
	out := make([]byte, 0, recoveryCodeLen+2)
	for i, b := range buf {
		if i == 4 || i == 8 {
			out = append(out, '-')
		}
		out = append(out, inviteAlphabet[int(b)%len(inviteAlphabet)])
	}
	return string(out), nil
}

// HashRecoveryCode returns the hex SHA-256 of the normalized code. Only this
// hash is stored; the plaintext code is shown once and never persisted.
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(NormalizeRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}
