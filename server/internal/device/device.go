// Package device knows camera phones by their key (design 5.3): a QR code
// pairs a phone once, and from then on the phone signs what it sends.
package device

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"strings"
	"sync"
	"time"
)

const (
	pairingLife   = 10 * time.Minute
	challengeLife = 30 * time.Second
	maxOpen       = 256
)

// Pairing holds the one code that works right now.
type Pairing struct {
	now func() time.Time

	mu      sync.Mutex
	code    string
	expires time.Time
}

func NewPairing(now func() time.Time) *Pairing { return &Pairing{now: now} }

// New makes a code. An earlier one stops working.
func (p *Pairing) New() (code string, expires time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.code, p.expires = rand.Text(), p.now().Add(pairingLife)
	return p.code, p.expires
}

// Use reports whether the code is right, and spends it.
func (p *Pairing) Use(code string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.code == "" || !p.now().Before(p.expires) || subtle.ConstantTimeCompare([]byte(code), []byte(p.code)) != 1 {
		return false
	}
	p.code = ""
	return true
}

type challenge struct {
	device  string
	expires time.Time
}

// Challenges are one-time numbers. A phone signs one with each request, so a
// recorded request cannot be sent again.
type Challenges struct {
	now func() time.Time

	mu   sync.Mutex
	open map[string]challenge
}

func NewChallenges(now func() time.Time) *Challenges {
	return &Challenges{now: now, open: map[string]challenge{}}
}

func (c *Challenges) New(device string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for n, ch := range c.open {
		if !now.Before(ch.expires) || len(c.open) >= maxOpen {
			delete(c.open, n)
		}
	}
	nonce := rand.Text()
	c.open[nonce] = challenge{device, now.Add(challengeLife)}
	return nonce
}

// Verify checks the signature of a request and spends the nonce either way.
func (c *Challenges) Verify(publicKey []byte, path, device, nonce string, body, signature []byte) bool {
	c.mu.Lock()
	ch, ok := c.open[nonce]
	delete(c.open, nonce)
	c.mu.Unlock()
	if !ok || ch.device != device || !c.now().Before(ch.expires) {
		return false
	}
	key := parseKey(publicKey)
	if key == nil {
		return false
	}
	sum := sha256.Sum256(Message(path, device, nonce, body))
	return ecdsa.VerifyASN1(key, sum[:], signature)
}

// Message is what the phone signs with ECDSA P-256 and SHA-256. The Android
// app builds the same text in Signing.kt.
func Message(path, device, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{"ihcam1", path, device, nonce, base64.RawURLEncoding.EncodeToString(sum[:])}, "\n"))
}

// ValidKey reports whether b is a P-256 public key in PKIX form.
func ValidKey(b []byte) bool { return parseKey(b) != nil }

func parseKey(b []byte) *ecdsa.PublicKey {
	k, err := x509.ParsePKIXPublicKey(b)
	if err != nil {
		return nil
	}
	ec, ok := k.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil
	}
	return ec
}
