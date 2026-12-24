package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/auth"
	"github.com/eternalteach/in-house-camera/server/internal/cameras"
	"github.com/eternalteach/in-house-camera/server/internal/device"
	"github.com/eternalteach/in-house-camera/server/internal/go2rtc"
	"github.com/eternalteach/in-house-camera/server/internal/rtc"
	"github.com/eternalteach/in-house-camera/server/internal/secret"
	"github.com/eternalteach/in-house-camera/server/internal/store"
)

const (
	host     = "192.168.0.20:8443"
	password = "correct horse battery"
)

type fixture struct {
	t      *testing.T
	s      *Server
	now    time.Time
	log    *lockedBuffer
	cookie *http.Cookie
	addr   string // of the client
	key    []byte // TOTP secret
}

// lockedBuffer holds the log, which cameras write from the background.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, now: time.Unix(1_800_000_000, 0), log: &lockedBuffer{}, addr: "192.168.0.7:5555"}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(f.log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	box, err := secret.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "cam.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := rtc.New([]netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:0")})
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return f.now }
	m := cameras.New(cameras.Options{Store: st, Engine: engine, Go2rtc: &go2rtc.Client{API: "http://127.0.0.1:1"}, Now: now,
		Check: func(_ context.Context, raw string) (string, error) { return raw, nil }})
	f.s, err = New(Options{Store: st, Cameras: m, Engine: engine, Now: now, Hosts: []string{host}, DeviceHost: host, Pin: "PIN"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); engine.Close(); st.Close() })
	return f
}

type reply struct {
	code   int
	body   string
	header http.Header
}

func (r reply) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(r.body), &m); err != nil {
		t.Fatalf("%q: %v", r.body, err)
	}
	return m
}

func (f *fixture) send(h http.Handler, method, path string, body any, change func(*http.Request)) reply {
	f.t.Helper()
	var rd io.Reader
	kind := "application/json"
	switch b := body.(type) {
	case nil:
	case string:
		rd, kind = strings.NewReader(b), "application/sdp"
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	r := httptest.NewRequest(method, "https://"+host+"/api/v1"+path, rd)
	r.RemoteAddr = f.addr
	if rd != nil {
		r.Header.Set("Content-Type", kind)
	}
	r.Header.Set("Origin", "https://"+host)
	if f.cookie != nil {
		r.AddCookie(f.cookie)
	}
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return reply{w.Code, w.Body.String(), w.Header()}
}

func (f *fixture) admin(method, path string, body any) reply {
	f.t.Helper()
	return f.send(f.s.Admin(), method, path, body, nil)
}

type obj = map[string]any

func (f *fixture) code() string {
	return auth.TOTPAt(f.key, f.now)
}

// setup makes the account and leaves the fixture logged in.
func (f *fixture) setup() {
	f.t.Helper()
	r := f.admin("POST", "/setup/account", obj{"code": f.s.SetupCode(), "username": "gb", "password": password})
	if r.code != 200 {
		f.t.Fatalf("setup: %d %s", r.code, r.body)
	}
	f.keepKey(r.json(f.t)["totp_uri"].(string))
	f.login(f.admin("POST", "/setup/confirm", obj{"setup_token": r.json(f.t)["setup_token"], "totp": f.code()}))
	f.now = f.now.Add(time.Minute) // so the next code is a new one
}

func (f *fixture) keepKey(uri string) {
	u, err := url.Parse(uri)
	if err != nil {
		f.t.Fatal(err)
	}
	f.key, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(u.Query().Get("secret"))
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) login(r reply) {
	f.t.Helper()
	if r.code != 204 {
		f.t.Fatalf("no session: %d %s", r.code, r.body)
	}
	c, err := http.ParseSetCookie(r.header.Get("Set-Cookie"))
	if err != nil {
		f.t.Fatal(err)
	}
	if c.Name != "__Host-session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		f.t.Fatalf("weak cookie: %+v", c)
	}
	f.cookie = c
}

func (f *fixture) mfaToken() string {
	f.t.Helper()
	r := f.admin("POST", "/auth/login", obj{"username": "gb", "password": password})
	if r.code != 200 {
		f.t.Fatalf("login: %d %s", r.code, r.body)
	}
	return r.json(f.t)["mfa_token"].(string)
}

func TestSetupThenLogin(t *testing.T) {
	f := newFixture(t)
	if r := f.admin("GET", "/setup/status", nil); r.json(t)["needed"] != true {
		t.Fatal(r.body)
	}
	code := f.s.SetupCode()
	if len(code) < 20 {
		t.Fatalf("setup code %q is short", code)
	}
	if r := f.admin("POST", "/setup/account", obj{"code": "wrong", "username": "gb", "password": password}); r.code != 403 {
		t.Fatalf("wrong setup code: %d", r.code)
	}
	if r := f.admin("POST", "/setup/account", obj{"code": code, "username": "gb", "password": "short"}); r.code != 400 {
		t.Fatalf("short password: %d", r.code)
	}
	r := f.admin("POST", "/setup/account", obj{"code": code, "username": "gb", "password": password}).json(t)
	f.keepKey(r["totp_uri"].(string))
	if r := f.admin("POST", "/setup/confirm", obj{"setup_token": r["setup_token"], "totp": "000000"}); r.code != 403 {
		t.Fatalf("wrong one-time code: %d", r.code)
	}
	if r := f.admin("GET", "/cameras", nil); r.code != 401 {
		t.Fatalf("no account yet, but /cameras answers %d", r.code)
	}
	f.login(f.admin("POST", "/setup/confirm", obj{"setup_token": r["setup_token"], "totp": f.code()}))
	if r := f.admin("GET", "/cameras", nil); r.code != 200 {
		t.Fatalf("%d %s", r.code, r.body)
	}
	// Setup is closed for good.
	if r := f.admin("GET", "/setup/status", nil); r.json(t)["needed"] != false {
		t.Fatal(r.body)
	}
	if r := f.admin("POST", "/setup/account", obj{"code": code, "username": "x", "password": password}); r.code != 403 {
		t.Fatalf("second setup: %d", r.code)
	}

	f.cookie = nil
	token := f.mfaToken()
	if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": f.code()}); r.code != 403 {
		t.Fatalf("the code from the setup worked again: %d", r.code)
	}
	f.now = f.now.Add(30 * time.Second)
	f.login(f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": f.code()}))
	f.now = f.now.Add(30 * time.Second)
	if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": f.code()}); r.code != 403 {
		t.Fatalf("the login step worked twice: %d", r.code)
	}
	if r := f.admin("POST", "/auth/logout", nil); r.code != 204 {
		t.Fatal(r.code)
	}
	if r := f.admin("GET", "/cameras", nil); r.code != 401 {
		t.Fatalf("after logout: %d", r.code)
	}
}

func TestSetupCodeChangesAfterTenWrongTries(t *testing.T) {
	f := newFixture(t)
	code := f.s.SetupCode()
	for range 10 {
		f.admin("POST", "/setup/account", obj{"code": "wrong", "username": "gb", "password": password})
	}
	if f.s.SetupCode() == code {
		t.Fatal("the code stayed the same")
	}
	if !strings.Contains(f.log.String(), f.s.SetupCode()) {
		t.Fatal("the new code is not in the log")
	}
}

func TestEverythingElseNeedsALogin(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.cookie = nil
	open := map[string]bool{
		"GET /api/v1/setup/status": true, "POST /api/v1/setup/account": true, "POST /api/v1/setup/confirm": true,
		"POST /api/v1/auth/login": true, "POST /api/v1/auth/mfa/totp": true,
	}
	routes := f.s.AdminRoutes()
	if len(routes) < 12 {
		t.Fatalf("only %d routes", len(routes))
	}
	for _, route := range routes {
		if open[route] {
			continue
		}
		method, path, _ := strings.Cut(route, " ")
		path = strings.TrimPrefix(strings.NewReplacer("{id}", "x", "{viewer}", "y").Replace(path), "/api/v1")
		for name, cookie := range map[string]*http.Cookie{"no": nil, "a made up": {Name: "__Host-session", Value: "x"}} {
			f.cookie = cookie
			if r := f.admin(method, path, nil); r.code != 401 {
				t.Errorf("%s with %s cookie: %d", route, name, r.code)
			}
		}
	}
}

func TestWrongPasswordsBlockThisAddressFor15Minutes(t *testing.T) {
	f := newFixture(t)
	f.setup()
	bad := obj{"username": "gb", "password": "wrong wrong wrong"}
	for i := range 5 {
		if r := f.admin("POST", "/auth/login", bad); r.code != 403 {
			t.Fatalf("try %d: %d", i, r.code)
		}
	}
	good := obj{"username": "gb", "password": password}
	if r := f.admin("POST", "/auth/login", good); r.code != 429 {
		t.Fatalf("after 5 tries: %d", r.code)
	}
	f.addr = "192.168.0.8:1"
	if r := f.admin("POST", "/auth/login", good); r.code != 200 {
		t.Fatalf("the owner is locked out from another device: %d", r.code)
	}
	f.addr = "192.168.0.7:1"
	f.now = f.now.Add(15 * time.Minute)
	if r := f.admin("POST", "/auth/login", good); r.code != 200 {
		t.Fatalf("after 15 minutes: %d", r.code)
	}
	unknown := f.admin("POST", "/auth/login", obj{"username": "nobody", "password": password})
	wrong := f.admin("POST", "/auth/login", bad)
	if unknown.code != wrong.code || unknown.body != wrong.body {
		t.Fatal("the answer tells whether a name exists")
	}
}

func TestWrongOneTimeCodesBlockTheAccountFromAnyAddress(t *testing.T) {
	f := newFixture(t)
	f.setup()
	token := f.mfaToken()
	for i := range 5 {
		if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": "000000"}); r.code != 403 {
			t.Fatalf("try %d: %d", i, r.code)
		}
	}
	if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": f.code()}); r.code != 403 {
		t.Fatalf("a sixth try in one login: %d", r.code)
	}
	f.addr = "192.168.0.99:1" // a new address does not help
	token = f.mfaToken()
	for range 5 {
		f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": "000000"})
	}
	f.addr = "192.168.0.100:1"
	token = f.mfaToken()
	if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": f.code()}); r.code != 429 {
		t.Fatalf("after 10 wrong codes: %d", r.code)
	}
	f.now = f.now.Add(15 * time.Minute)
	token = f.mfaToken()
	if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": token, "code": f.code()}); r.code != 204 {
		t.Fatalf("after 15 minutes: %d", r.code)
	}
}

func TestSessionEndsAfter30DaysAndCanBeEndedFromAnother(t *testing.T) {
	f := newFixture(t)
	f.setup()
	first := f.cookie
	start := f.now.Add(-time.Minute)
	f.cookie = nil
	f.login(f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": f.mfaToken(), "code": f.code()}))
	var list []obj
	json.Unmarshal([]byte(f.admin("GET", "/sessions", nil).body), &list)
	if len(list) != 2 {
		t.Fatalf("%d sessions", len(list))
	}
	for _, s := range list {
		if s["current"] == false {
			if r := f.admin("DELETE", "/sessions/"+s["id"].(string), nil); r.code != 204 {
				t.Fatal(r.code)
			}
		}
	}
	second := f.cookie
	f.cookie = first
	if r := f.admin("GET", "/cameras", nil); r.code != 401 {
		t.Fatalf("an ended session works: %d", r.code)
	}
	f.cookie = second
	f.now = start.Add(30*24*time.Hour + time.Minute - time.Second)
	if r := f.admin("GET", "/cameras", nil); r.code != 200 {
		t.Fatalf("just before 30 days: %d", r.code)
	}
	f.now = f.now.Add(time.Second)
	if r := f.admin("GET", "/cameras", nil); r.code != 401 {
		t.Fatalf("after 30 days: %d", r.code)
	}
}

func TestOtherSitesAndNamesAreRefused(t *testing.T) {
	f := newFixture(t)
	f.setup()
	for name, change := range map[string]func(*http.Request){
		"another origin":   func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"no origin":        func(r *http.Request) { r.Header.Del("Origin") },
		"null origin":      func(r *http.Request) { r.Header.Set("Origin", "null") },
		"a form":           func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") },
		"plain text":       func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		"another host":     func(r *http.Request) { r.Host = "evil.example"; r.Header.Set("Origin", "https://evil.example") },
		"a name of no one": func(r *http.Request) { r.Host = "" },
	} {
		if r := f.send(f.s.Admin(), "POST", "/devices/pairing", obj{}, change); r.code != 403 && r.code != 415 && r.code != 421 {
			t.Errorf("%s: %d", name, r.code)
		}
	}
	if r := f.send(f.s.Admin(), "GET", "/cameras", nil, func(r *http.Request) { r.Host = "evil.example" }); r.code != 421 {
		t.Errorf("reading under another name: %d", r.code)
	}
	r := f.admin("GET", "/cameras", nil)
	if !strings.Contains(r.header.Get("Content-Security-Policy"), "default-src 'self'") || r.header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(r.header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || r.header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %v", r.header)
	}
}

func TestCameraPasswordIsNeverShown(t *testing.T) {
	f := newFixture(t)
	f.setup()
	r := f.admin("POST", "/cameras", obj{"name": "현관", "url": "rtsp://admin:hunter2@192.168.0.31/s"})
	if r.code != 201 {
		t.Fatalf("%d %s", r.code, r.body)
	}
	time.Sleep(200 * time.Millisecond) // time for a failed connection to be logged
	list := f.admin("GET", "/cameras", nil)
	bad := f.admin("POST", "/cameras", obj{"name": "", "url": "rtsp://admin:hunter2@x"})
	if bad.code != 400 {
		t.Errorf("a camera without a name: %d", bad.code)
	}
	for where, text := range map[string]string{"the answer": r.body, "the list": list.body, "an error": bad.body, "the log": f.log.String()} {
		if strings.Contains(text, "hunter2") {
			t.Errorf("%s shows the password: %s", where, text)
		}
	}
	id := r.json(t)["id"].(string)
	if r := f.admin("POST", "/cameras/"+id+"/disable", nil); r.code != 204 {
		t.Errorf("disable: %d", r.code)
	}
	if r := f.admin("POST", "/cameras/"+id+"/live", "v=0\r\nm=video"); r.code != 409 {
		t.Errorf("watching a camera that is off: %d", r.code)
	}
	if r := f.admin("POST", "/cameras/nope/live", "v=0\r\nm=video"); r.code != 404 {
		t.Errorf("watching a missing camera: %d", r.code)
	}
	if r := f.admin("DELETE", "/cameras/"+id, nil); r.code != 204 {
		t.Errorf("delete: %d", r.code)
	}
	if r := f.admin("DELETE", "/cameras/"+id, nil); r.code != 404 {
		t.Errorf("delete twice: %d", r.code)
	}
}

type testPhone struct {
	f   *fixture
	key *ecdsa.PrivateKey
	id  string
}

func (f *fixture) device(method, path string, body any, change func(*http.Request)) reply {
	return f.send(f.s.Device(), method, path, body, func(r *http.Request) {
		r.Header.Del("Origin") // an app sends none
		r.Header.Del("Cookie")
		if change != nil {
			change(r)
		}
	})
}

func (f *fixture) pair() *testPhone {
	f.t.Helper()
	r := f.admin("POST", "/devices/pairing", obj{})
	if r.code != 200 {
		f.t.Fatalf("%d %s", r.code, r.body)
	}
	qr, err := url.Parse(r.json(f.t)["qr"].(string))
	if err != nil || qr.Scheme != "ihcam" || qr.Host != "pair" || qr.Query().Get("v") != "1" || qr.Query().Get("host") != host || qr.Query().Get("pin") != "PIN" {
		f.t.Fatalf("QR %v, %v", qr, err)
	}
	p := &testPhone{f: f}
	p.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&p.key.PublicKey)
	body := obj{"code": qr.Query().Get("code"), "name": "거실 폰", "public_key": base64.StdEncoding.EncodeToString(pub)}
	r = f.device("POST", "/device/pair", body, nil)
	if r.code != 201 {
		f.t.Fatalf("pair: %d %s", r.code, r.body)
	}
	p.id = r.json(f.t)["device_id"].(string)
	if r := f.device("POST", "/device/pair", body, nil); r.code != 403 {
		f.t.Fatalf("the QR code worked twice: %d", r.code)
	}
	return p
}

func (p *testPhone) post(path string, body any, tamper bool) reply {
	p.f.t.Helper()
	r := p.f.device("POST", "/device/challenge", obj{"device_id": p.id}, nil)
	if r.code != 200 {
		p.f.t.Fatalf("challenge: %d", r.code)
	}
	nonce := r.json(p.f.t)["nonce"].(string)
	raw, isText := body.(string)
	if !isText {
		j, _ := json.Marshal(body)
		raw = string(j)
	}
	sum := sha256.Sum256(device.Message("/api/v1"+path, p.id, nonce, []byte(raw)))
	sig, _ := ecdsa.SignASN1(rand.Reader, p.key, sum[:])
	if tamper {
		sig[len(sig)-1] ^= 1
	}
	return p.f.device("POST", path, body, func(r *http.Request) {
		r.Header.Set("X-Device", p.id)
		r.Header.Set("X-Nonce", nonce)
		r.Header.Set("X-Signature", base64.StdEncoding.EncodeToString(sig))
	})
}

func TestPhonePairsReportsAndIsCutOff(t *testing.T) {
	f := newFixture(t)
	f.setup()
	p := f.pair()
	health := obj{"battery": 80, "charging": true, "temperature": 31.5}
	r := p.post("/device/heartbeat", health, false)
	if r.code != 200 || r.json(t)["enabled"] != true || r.json(t)["preview_seconds"] != float64(15) {
		t.Fatalf("%d %s", r.code, r.body)
	}
	if r := f.admin("GET", "/cameras", nil); !strings.Contains(r.body, `"battery":80`) {
		t.Fatal(r.body)
	}
	if r := p.post("/device/heartbeat", health, true); r.code != 401 {
		t.Fatalf("a bad signature: %d", r.code)
	}
	if r := f.device("POST", "/device/whip", "v=0\r\nm=video", nil); r.code != 401 {
		t.Fatalf("no signature: %d", r.code)
	}
	if r := p.post("/device/whip", "nonsense", false); r.code != 400 {
		t.Fatalf("a bad offer: %d", r.code)
	}
	f.admin("POST", "/cameras/"+p.id+"/disable", nil)
	if r := p.post("/device/heartbeat", health, false); r.json(t)["enabled"] != false {
		t.Fatal("the phone is not told to stop")
	}
	if r := p.post("/device/whip", "v=0\r\nm=video", false); r.code != 409 {
		t.Fatalf("sending while switched off: %d", r.code)
	}
	f.admin("DELETE", "/cameras/"+p.id, nil)
	if r := p.post("/device/whip", "v=0\r\nm=video", false); r.code != 401 {
		t.Fatalf("a deleted phone: %d", r.code)
	}
}

func TestPhoneAndAdminAPIsAreSeparate(t *testing.T) {
	f := newFixture(t)
	f.setup()
	if r := f.device("GET", "/cameras", nil, nil); r.code != 404 {
		t.Errorf("the admin API on the camera side: %d", r.code)
	}
	if r := f.device("POST", "/auth/login", obj{}, nil); r.code != 404 {
		t.Errorf("the login on the camera side: %d", r.code)
	}
	if r := f.admin("POST", "/device/challenge", obj{"device_id": "x"}); r.code != 404 {
		t.Errorf("the phone API on the admin side: %d", r.code)
	}
	both := f.send(f.s.Both(), "GET", "/cameras", nil, nil)
	phone := f.send(f.s.Both(), "POST", "/device/challenge", obj{"device_id": "x"}, func(r *http.Request) { r.Header.Del("Origin") })
	if both.code != 200 || phone.code != 200 {
		t.Errorf("one address for both: %d, %d", both.code, phone.code)
	}
}

func TestResetOnTheServerOpensTheSetupAgainAndCutsSessions(t *testing.T) {
	f := newFixture(t)
	f.setup()
	if err := f.s.opt.Store.ResetLogin(); err != nil { // what "camserver reset-login" does from another process
		t.Fatal(err)
	}
	f.s.watchdogStep()
	if r := f.admin("GET", "/cameras", nil); r.code != 401 {
		t.Fatalf("an old session works: %d", r.code)
	}
	if f.s.SetupCode() == "" || f.admin("GET", "/setup/status", nil).json(t)["needed"] != true {
		t.Fatal("the setup did not open")
	}
	f.cookie = nil
	f.setup()
}

func TestSomeoneWithoutThePasswordCannotLockTheOwnerOut(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addr = "192.168.0.66:1"
	for range 20 {
		if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": "made up", "code": "000000"}); r.code != 403 {
			t.Fatalf("a made up login step: %d", r.code)
		}
	}
	f.addr = "192.168.0.7:1"
	if r := f.admin("POST", "/auth/mfa/totp", obj{"mfa_token": f.mfaToken(), "code": f.code()}); r.code != 204 {
		t.Fatalf("the owner is locked out: %d", r.code)
	}
}
