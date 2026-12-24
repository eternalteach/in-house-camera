package device

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"testing"
	"time"
)

func TestPairingCodeWorksOnceForTenMinutes(t *testing.T) {
	now := time.Unix(1000, 0)
	p := NewPairing(func() time.Time { return now })
	code, expires := p.New()
	if !expires.Equal(now.Add(10*time.Minute)) || len(code) < 20 {
		t.Fatalf("code %q until %v", code, expires)
	}
	now = now.Add(10*time.Minute - time.Second)
	if p.Use("wrong") || p.Use("") {
		t.Fatal("a wrong code was accepted")
	}
	if !p.Use(code) {
		t.Fatal("refused just before 10 minutes")
	}
	if p.Use(code) {
		t.Fatal("the code worked twice")
	}
	code, _ = p.New()
	now = now.Add(10 * time.Minute)
	if p.Use(code) {
		t.Fatal("the code worked after 10 minutes")
	}
	old, _ := p.New()
	p.New()
	if p.Use(old) {
		t.Fatal("an older QR code still works after a new one was shown")
	}
}

func signed(t *testing.T, key *ecdsa.PrivateKey, path, id, nonce string, body []byte) []byte {
	t.Helper()
	sum := sha256.Sum256(Message(path, id, nonce, body))
	sig, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func TestOnlyTheKeyHolderPassesAndANonceWorksOnce(t *testing.T) {
	now := time.Unix(1000, 0)
	c := NewChallenges(func() time.Time { return now })
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	body := []byte("v=0")

	nonce := c.New("d1")
	if !c.Verify(pub, "/whip", "d1", nonce, body, signed(t, key, "/whip", "d1", nonce, body)) {
		t.Fatal("a good signature was refused")
	}
	if c.Verify(pub, "/whip", "d1", nonce, body, signed(t, key, "/whip", "d1", nonce, body)) {
		t.Fatal("the nonce worked twice")
	}
	for name, try := range map[string]func(nonce string) bool{
		"another key": func(n string) bool {
			return c.Verify(pub, "/whip", "d1", n, body, signed(t, other, "/whip", "d1", n, body))
		},
		"another body": func(n string) bool {
			return c.Verify(pub, "/whip", "d1", n, []byte("x"), signed(t, key, "/whip", "d1", n, body))
		},
		"another path": func(n string) bool {
			return c.Verify(pub, "/whip", "d1", n, body, signed(t, key, "/heartbeat", "d1", n, body))
		},
		"another device": func(n string) bool {
			return c.Verify(pub, "/whip", "d2", n, body, signed(t, key, "/whip", "d2", n, body))
		},
		"no signature": func(n string) bool { return c.Verify(pub, "/whip", "d1", n, body, nil) },
		"a made up nonce": func(string) bool {
			return c.Verify(pub, "/whip", "d1", "mine", body, signed(t, key, "/whip", "d1", "mine", body))
		},
		"a late answer": func(n string) bool {
			now = now.Add(time.Minute)
			return c.Verify(pub, "/whip", "d1", n, body, signed(t, key, "/whip", "d1", n, body))
		},
	} {
		if try(c.New("d1")) {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestPublicKeyMustBeP256(t *testing.T) {
	good, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	big, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	g, _ := x509.MarshalPKIXPublicKey(&good.PublicKey)
	b, _ := x509.MarshalPKIXPublicKey(&big.PublicKey)
	if !ValidKey(g) || ValidKey(b) || ValidKey(nil) || ValidKey([]byte("x")) {
		t.Fatal("wrong decision")
	}
}

func TestManyChallengesDoNotFillTheMemory(t *testing.T) {
	c := NewChallenges(time.Now)
	for range 10000 {
		c.New("d1")
	}
	if len(c.open) > maxOpen {
		t.Fatalf("%d open", len(c.open))
	}
}
