package mail

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRecoveryCodes(t *testing.T) {
	for _, in := range []string{
		"abcd-efgh-jklm",
		"  ABCD-EFGH-JKLM  ",
		"ABCD EFGH JKLM",
		"ABCDEFGHJKLM",
	} {
		if got := NormalizeRecoveryCode(in); got != "ABCD-EFGH-JKLM" {
			t.Errorf("NormalizeRecoveryCode(%q) = %q, want ABCD-EFGH-JKLM", in, got)
		}
		if err := ValidateRecoveryCode(in); err != nil {
			t.Errorf("ValidateRecoveryCode(%q) = %v", in, err)
		}
	}
	for _, bad := range []string{"", "ABCD-EFGH", "ABCD-EFGH-JKL", "ABCD-EFGH-JKLMI", "ABCD-EFGH-JKLM0", "ABCD-EFGH-JKL1"} {
		if err := ValidateRecoveryCode(bad); !errors.Is(err, ErrRecoveryMalformed) {
			t.Errorf("ValidateRecoveryCode(%q) = %v, want ErrRecoveryMalformed", bad, err)
		}
	}

	// bytes 0..11 map to alphabet indices 0..11 -> A..H, J, K, L, M
	code, err := MintRecoveryCode(bytes.NewReader([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}))
	if err != nil {
		t.Fatalf("MintRecoveryCode: %v", err)
	}
	if code != "ABCD-EFGH-JKLM" {
		t.Errorf("MintRecoveryCode = %q, want ABCD-EFGH-JKLM", code)
	}
	if err := ValidateRecoveryCode(code); err != nil {
		t.Errorf("minted code invalid: %v", err)
	}
	if _, err := MintRecoveryCode(bytes.NewReader([]byte{1, 2})); err == nil {
		t.Error("MintRecoveryCode should fail on short reader")
	}

	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c, err := MintRecoveryCode(nil)
		if err != nil {
			t.Fatalf("MintRecoveryCode: %v", err)
		}
		if err := ValidateRecoveryCode(c); err != nil {
			t.Fatalf("minted %q invalid: %v", c, err)
		}
		seen[c] = true
	}
	if len(seen) < 195 {
		t.Errorf("minted recovery codes not random enough: %d unique of 200", len(seen))
	}

	h := HashRecoveryCode("abcd efgh jklm")
	if len(h) != 64 || strings.ToLower(h) != h {
		t.Errorf("HashRecoveryCode = %q, want 64 lowercase hex chars", h)
	}
	if h != HashRecoveryCode("ABCD-EFGH-JKLM") {
		t.Error("hash should normalize the code first")
	}
	if h == HashRecoveryCode("ABCD-EFGH-JKLN") {
		t.Error("different codes should hash differently")
	}
}

func TestRecoverUsernameReserved(t *testing.T) {
	if err := ValidateUsername("recover"); !errors.Is(err, ErrUsernameReserved) {
		t.Fatalf("ValidateUsername(recover) = %v, want ErrUsernameReserved", err)
	}
}
