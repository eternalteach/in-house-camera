package tlsca

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/secret"
)

func open(t *testing.T, dir string, now time.Time, ips ...string) *Manager {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "secrets"), 0o700)
	os.MkdirAll(filepath.Join(dir, "tls"), 0o700)
	os.MkdirAll(filepath.Join(dir, "public"), 0o755)
	box, err := secret.Open(filepath.Join(dir, "secrets"))
	if err != nil {
		t.Fatal(err)
	}
	var addrs []netip.Addr
	for _, ip := range ips {
		addrs = append(addrs, netip.MustParseAddr(ip))
	}
	m, err := Open(dir, box, addrs, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func verify(m *Manager, dir, ip string, at time.Time) error {
	pemBytes, err := os.ReadFile(filepath.Join(dir, "public", "ca.crt"))
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pemBytes)
	cert, err := m.Certificate(nil)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return err
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: at, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return err
	}
	return leaf.VerifyHostname(ip)
}

func TestTheCertificateIsTrustedWithTheCAForTheServerAddressOnly(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	m := open(t, dir, now, "192.168.0.20", "192.168.50.2")
	for _, ip := range []string{"192.168.0.20", "192.168.50.2"} {
		if err := verify(m, dir, ip, now); err != nil {
			t.Errorf("%s: %v", ip, err)
		}
	}
	if err := verify(m, dir, "192.168.0.21", now); err == nil {
		t.Error("the certificate is valid for another address")
	}
}

func TestTheCACannotVouchForAnythingElse(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	m := open(t, dir, now, "192.168.0.20")
	roots := x509.NewCertPool()
	roots.AddCert(m.ca)
	for name, tmpl := range map[string]*x509.Certificate{
		"another address": {IPAddresses: []net.IP{net.ParseIP("192.168.0.99")}},
		"a web site":      {DNSNames: []string{"bank.example"}},
	} {
		der, err := m.sign(tmpl, now)
		if err != nil {
			t.Fatal(err)
		}
		leaf, _ := x509.ParseCertificate(der)
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now}); err == nil {
			t.Errorf("a certificate for %s was trusted", name)
		}
	}
}

func TestRestartKeepsTheCAAndThePin(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	first := open(t, dir, now, "192.168.0.20")
	second := open(t, dir, now.Add(time.Hour), "192.168.0.20")
	if first.Fingerprint() != second.Fingerprint() {
		t.Error("the CA changed: every device would need it installed again")
	}
	if first.Pin() != second.Pin() || len(first.Pin()) != 43 {
		t.Errorf("pin changed or is not base64url SHA-256: %q, %q", first.Pin(), second.Pin())
	}
}

func TestRenewsBeforeExpiryWithTheSamePin(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	clock := now
	m := open(t, dir, now, "192.168.0.20")
	m.now = func() time.Time { return clock }
	pin := m.Pin()
	before, _ := m.Certificate(nil)
	clock = now.Add((397 - 29) * 24 * time.Hour) // 29 days left
	after, err := m.Certificate(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if string(before.Certificate[0]) == string(after.Certificate[0]) {
		t.Fatal("not renewed 30 days before expiry")
	}
	if err := verify(m, dir, "192.168.0.20", clock); err != nil {
		t.Fatal(err)
	}
	if m.Pin() != pin {
		t.Fatal("the pin changed: paired phones would be cut off")
	}
}

func TestPrivateKeysAreNotReadableOnDisk(t *testing.T) {
	dir := t.TempDir()
	open(t, dir, time.Now(), "192.168.0.20")
	filepath.WalkDir(dir, func(path string, d os.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(path)
		if _, err := x509.ParsePKCS8PrivateKey(b); err == nil || containsKeyPEM(b) {
			t.Errorf("%s holds a private key in the clear", path)
		}
		return nil
	})
}

func containsKeyPEM(b []byte) bool {
	return len(b) > 0 && (string(b[:min(len(b), 27)]) == "-----BEGIN PRIVATE KEY-----")
}
