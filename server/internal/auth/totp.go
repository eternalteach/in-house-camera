package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

const totpPeriod = 30

// NewTOTPSecret returns 160 random bits, the size RFC 4226 recommends.
func NewTOTPSecret() []byte {
	secret := make([]byte, 20)
	rand.Read(secret)
	return secret
}

// TOTPURI is what the authenticator app reads from the QR code.
func TOTPURI(secret []byte, account string) string {
	const issuer = "in-house-camera"
	label := url.PathEscape(issuer + ":" + account)
	key := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	return "otpauth://totp/" + label + "?secret=" + key + "&issuer=" + issuer
}

// CheckTOTP accepts the current code and its two neighbours. lastUsed is the
// step of the last accepted code: that step and older ones are refused, so a
// code works once. The caller stores the returned step.
func CheckTOTP(secret []byte, code string, now time.Time, lastUsed int64) (step int64, ok bool) {
	current := now.Unix() / totpPeriod
	for step := current - 1; step <= current+1; step++ {
		if step > lastUsed && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func totpCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}

// TOTPAt is the code an authenticator app shows at the given time.
func TOTPAt(secret []byte, at time.Time) string { return totpCode(secret, at.Unix()/totpPeriod) }
