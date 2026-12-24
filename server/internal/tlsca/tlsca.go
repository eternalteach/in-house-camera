// Package tlsca is certificate method C of the design (7.4): the server makes
// its own certificate authority and certificate. The person installs the CA on
// the devices that watch; camera phones pin the server key instead.
package tlsca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/secret"
)

const (
	day         = 24 * time.Hour
	caLifetime  = 3650 * day
	lifetime    = 397 * day
	renewBefore = 30 * day
)

type Manager struct {
	now   func() time.Time
	ips   []net.IP
	ca    *x509.Certificate
	caKey *ecdsa.PrivateKey
	key   *ecdsa.PrivateKey

	mu   sync.Mutex
	cert *tls.Certificate
}

// Open loads the CA and the server key from dir, or makes them. When the
// server addresses are not covered by the CA, it makes a new CA.
func Open(dir string, box *secret.Box, addrs []netip.Addr, now func() time.Time) (*Manager, error) {
	m := &Manager{now: now}
	for _, a := range addrs {
		m.ips = append(m.ips, net.IP(a.AsSlice()))
	}
	var err error
	if m.key, err = loadKey(filepath.Join(dir, "secrets", "server.key"), box); err != nil {
		return nil, err
	}
	if m.caKey, err = loadKey(filepath.Join(dir, "secrets", "ca.key"), box); err != nil {
		return nil, err
	}
	caPath := filepath.Join(dir, "public", "ca.crt")
	if m.ca, err = loadCA(caPath); err != nil {
		return nil, err
	}
	if m.ca == nil || !m.ca.PublicKey.(*ecdsa.PublicKey).Equal(&m.caKey.PublicKey) || !m.covers(m.ca) || now().After(m.ca.NotAfter.Add(-lifetime)) {
		if err := m.makeCA(caPath); err != nil {
			return nil, err
		}
	}
	_, err = m.Certificate(nil)
	return m, err
}

// Certificate is used as tls.Config.GetCertificate. It renews the certificate
// 30 days before it ends and keeps the key, so pins stay valid.
func (m *Manager) Certificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if m.cert != nil && now.Before(m.cert.Leaf.NotAfter.Add(-renewBefore)) {
		return m.cert, nil
	}
	der, err := m.sign(&x509.Certificate{IPAddresses: m.ips}, now)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	m.cert = &tls.Certificate{Certificate: [][]byte{der, m.ca.Raw}, PrivateKey: m.key, Leaf: leaf}
	return m.cert, nil
}

// Pin is the SHA-256 of the server's public key, for camera phones.
func (m *Manager) Pin() string {
	spki, err := x509.MarshalPKIXPublicKey(&m.key.PublicKey)
	if err != nil {
		panic(err) // cannot happen for a P-256 key
	}
	sum := sha256.Sum256(spki)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Fingerprint is the SHA-256 of the CA certificate as devices show it.
func (m *Manager) Fingerprint() string {
	sum := sha256.Sum256(m.ca.Raw)
	return strings.ReplaceAll(fmt.Sprintf("% X", sum[:]), " ", ":")
}

func (m *Manager) covers(ca *x509.Certificate) bool {
	for _, ip := range m.ips {
		if !slices.ContainsFunc(ca.PermittedIPRanges, func(n *net.IPNet) bool { return n.Contains(ip) }) {
			return false
		}
	}
	return true
}

func (m *Manager) makeCA(path string) error {
	now := m.now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "in-house-camera " + now.Format("2006-01-02")},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(caLifetime),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign,
		// This CA can vouch for this server's addresses and nothing else, so a
		// stolen CA key cannot fake other sites. Without a DNS entry all names
		// would be allowed; "invalid" is a name that never exists (RFC 6761).
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         []string{"invalid"},
	}
	for _, ip := range m.ips {
		tmpl.PermittedIPRanges = append(tmpl.PermittedIPRanges, &net.IPNet{IP: ip, Mask: net.CIDRMask(len(ip)*8, len(ip)*8)})
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &m.caKey.PublicKey, m.caKey)
	if err != nil {
		return err
	}
	if m.ca, err = x509.ParseCertificate(der); err != nil {
		return err
	}
	return replaceFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

func (m *Manager) sign(tmpl *x509.Certificate, now time.Time) ([]byte, error) {
	tmpl.SerialNumber = serial()
	tmpl.Subject = pkix.Name{CommonName: "in-house-camera server"}
	tmpl.NotBefore = now.Add(-time.Hour)
	tmpl.NotAfter = now.Add(lifetime)
	tmpl.KeyUsage = x509.KeyUsageDigitalSignature
	tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	return x509.CreateCertificate(rand.Reader, tmpl, m.ca, &m.key.PublicKey, m.caKey)
}

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
	if err != nil {
		panic(err) // crypto/rand does not fail
	}
	return n.Add(n, big.NewInt(1))
}

func loadCA(path string) (*x509.Certificate, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("%s is damaged", path)
	}
	return x509.ParseCertificate(block.Bytes)
}

// loadKey reads a P-256 key sealed with the master key, or makes one.
func loadKey(path string, box *secret.Box) (*ecdsa.PrivateKey, error) {
	context := "key:" + filepath.Base(path)
	sealed, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return nil, err
		}
		return key, replaceFile(path, box.Seal(der, context), 0o600)
	}
	if err != nil {
		return nil, err
	}
	der, err := box.Unseal(sealed, context)
	if err != nil {
		return nil, fmt.Errorf("%s does not open with this master key: %w", path, err)
	}
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	ec, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s holds another kind of key", path)
	}
	return ec, nil
}

// replaceFile writes next to the target and renames, so a power cut leaves
// either the old file or the new one.
func replaceFile(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
