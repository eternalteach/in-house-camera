package auth

import (
	"testing"
	"time"
)

// Vectors from RFC 6238 appendix B (SHA-1, secret "12345678901234567890"),
// cut to the 6 digits that authenticator apps show.
func TestTOTPMatchesRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	} {
		if got := totpCode(secret, unix/30); got != want {
			t.Errorf("time %d: got %s, want %s", unix, got, want)
		}
	}
}

func TestTOTPWindowAndReplay(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(2000000000, 0)
	step := now.Unix() / 30
	for offset, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		used, ok := CheckTOTP(secret, totpCode(secret, step+offset), now, 0)
		if ok != want {
			t.Errorf("code %d steps away: accepted=%v, want %v", offset, ok, want)
		}
		if ok && used != step+offset {
			t.Errorf("used step %d, want %d", used, step+offset)
		}
	}
	// A code that was used once, or an older one, never works again.
	code := totpCode(secret, step)
	used, _ := CheckTOTP(secret, code, now, 0)
	if _, ok := CheckTOTP(secret, code, now, used); ok {
		t.Error("the same code worked twice")
	}
	if _, ok := CheckTOTP(secret, totpCode(secret, step-1), now, used); ok {
		t.Error("an older code worked after a newer one")
	}
	if _, ok := CheckTOTP(secret, "", now, 0); ok {
		t.Error("an empty code was accepted")
	}
}
