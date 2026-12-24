//go:build e2e

// Package e2e tries the containers as they are installed. Run it through
// deploy/test/run.sh, which makes a small network with a pretend camera.
package e2e

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"

	"github.com/eternalteach/in-house-camera/server/internal/auth"
	"github.com/eternalteach/in-house-camera/server/internal/device"
)

var (
	base    = os.Getenv("E2E_URL")
	data    = os.Getenv("E2E_DATA")
	camera  = os.Getenv("E2E_CAMERA") // host:port
	compose = strings.Fields(os.Getenv("E2E_COMPOSE"))
)

const cameraPassword = "hunter2-secret"

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command(compose[0], append(compose[1:], args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

type client struct {
	t *testing.T
	http.Client
}

func newClient(t *testing.T) *client {
	pem, err := os.ReadFile(filepath.Join(data, "public", "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	jar, _ := cookiejar.New(nil)
	return &client{t, http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}}
}

func (c *client) do(method, path string, body []byte, kind string, headers map[string]string) (int, []byte, http.Header) {
	c.t.Helper()
	req, _ := http.NewRequest(method, base+"/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Origin", base)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header
}

func (c *client) json(method, path string, in any, want int) map[string]any {
	c.t.Helper()
	body, _ := json.Marshal(in)
	code, b, _ := c.do(method, path, body, "application/json", nil)
	if code != want {
		c.t.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

func (c *client) status(id string) string {
	_, b, _ := c.do("GET", "/cameras", nil, "application/json", nil)
	if strings.Contains(string(b), cameraPassword) {
		c.t.Fatal("the list shows the camera password")
	}
	var list []struct{ ID, Status string }
	json.Unmarshal(b, &list)
	for _, v := range list {
		if v.ID == id {
			return v.Status
		}
	}
	return "missing"
}

func eventually(t *testing.T, what string, limit time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

type viewer struct {
	packets atomic.Int64
	first   time.Duration
	h264    chan []byte // the first 30 pictures
}

func newPeer(t *testing.T) *webrtc.PeerConnection {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

func offer(t *testing.T, pc *webrtc.PeerConnection) string {
	o, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(o); err != nil {
		t.Fatal(err)
	}
	return pc.LocalDescription().SDP
}

func (c *client) watch(id string) *viewer {
	c.t.Helper()
	v, began := &viewer{h264: make(chan []byte, 1)}, time.Now()
	pc := newPeer(c.t)
	pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		var depack codecs.H264Packet
		var file []byte
		pictures := 0
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			if out, err := depack.Unmarshal(p.Payload); err == nil && pictures < 30 {
				file = append(file, out...)
				if p.Marker {
					if pictures++; pictures == 30 {
						v.h264 <- file
					}
				}
			}
			if v.packets.Add(1) == 1 {
				v.first = time.Since(began)
			}
		}
	})
	code, b, _ := c.do("POST", "/cameras/"+id+"/live", []byte(offer(c.t, pc)), "application/sdp", nil)
	if code != 201 {
		c.t.Fatalf("watch: %d %s", code, b)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(b)}); err != nil {
		c.t.Fatal(err)
	}
	return v
}

func (v *viewer) grows() bool {
	n := v.packets.Load()
	time.Sleep(400 * time.Millisecond)
	return v.packets.Load() > n
}

func TestTheWholeWay(t *testing.T) {
	c := newClient(t)
	log := docker(t, "logs", "camserver")
	m := regexp.MustCompile(`setup_code=(\w+)`).FindAllStringSubmatch(log, -1)
	if m == nil {
		t.Fatalf("no setup code in the log:\n%s", log)
	}
	r := c.json("POST", "/setup/account", map[string]any{"code": m[len(m)-1][1], "username": "gb", "password": "correct horse battery"}, 200)
	uri, _ := url.Parse(r["totp_uri"].(string))
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(uri.Query().Get("secret"))
	c.json("POST", "/setup/confirm", map[string]any{"setup_token": r["setup_token"], "totp": auth.TOTPAt(secret, time.Now())}, 204)

	for _, bad := range []string{"127.0.0.1", strings.Split(strings.TrimPrefix(base, "https://"), ":")[0], "172.17.0.1"} {
		c.json("POST", "/cameras", map[string]any{"name": "x", "url": "rtsp://" + bad + "/x"}, 400)
	}
	id := c.json("POST", "/cameras", map[string]any{"name": "현관", "url": "rtsp://admin:" + cameraPassword + "@" + camera + "/stream1"}, 201)["id"].(string)
	eventually(t, "camera online", 15*time.Second, func() bool { return c.status(id) == "online" })

	v := c.watch(id)
	eventually(t, "video", 5*time.Second, func() bool { return v.packets.Load() > 40 })
	t.Logf("first video after %v", v.first)
	if v.first > time.Second {
		t.Errorf("first video took %v, the design wants 1 s", v.first)
	}
	t.Run("the pictures decode", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "v.h264")
		os.WriteFile(file, <-v.h264, 0o600)
		out, err := exec.Command("ffprobe", "-v", "error", "-count_frames", "-show_entries", "stream=codec_name,width,height,nb_read_frames", "-of", "csv=p=0", file).CombinedOutput()
		if err != nil || string(out) != "h264,320,240,30\n" {
			t.Fatalf("%v %s", err, out)
		}
		t.Logf("decoded: %s", out)
	})

	t.Run("a phone", func(t *testing.T) { phone(t, c) })

	t.Run("no camera password on the disk or in the log", func(t *testing.T) {
		filepath.WalkDir(data, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				t.Error(err)
				return nil
			}
			if b, _ := os.ReadFile(path); !d.IsDir() && bytes.Contains(b, []byte(cameraPassword)) {
				t.Errorf("%s holds it", path)
			}
			return nil
		})
		if strings.Contains(docker(t, "logs"), cameraPassword) {
			t.Error("a log holds it")
		}
		if strings.Contains(docker(t, "exec", "go2rtc", "sh", "-c", "cat /ipc/* /config/* 2>/dev/null; true"), cameraPassword) {
			t.Error("a go2rtc file holds it")
		}
	})

	t.Run("go2rtc starts again", func(t *testing.T) {
		docker(t, "restart", "-t", "1", "go2rtc")
		eventually(t, "video goes on for the same viewer", 40*time.Second, v.grows)
	})

	t.Run("camserver starts again", func(t *testing.T) {
		docker(t, "restart", "camserver")
		eventually(t, "the server answers", 15*time.Second, func() bool {
			res, err := c.Get(base + "/api/v1/cameras")
			if err != nil {
				return false
			}
			res.Body.Close()
			return res.StatusCode == 200 // the login is still good
		})
		eventually(t, "camera online", 20*time.Second, func() bool { return c.status(id) == "online" })
	})

	t.Run("a reset on the server cuts the video", func(t *testing.T) {
		v := c.watch(id)
		eventually(t, "video", 5*time.Second, func() bool { return v.packets.Load() > 20 })
		docker(t, "exec", "camserver", "/usr/local/bin/camserver", "reset-login")
		began := time.Now()
		eventually(t, "the video stops", 5*time.Second, func() bool { return !v.grows() })
		t.Logf("stopped after %v", time.Since(began))
		if code, _, _ := c.do("GET", "/cameras", nil, "application/json", nil); code != 401 {
			t.Fatalf("the old login still works: %d", code)
		}
		if !strings.Contains(docker(t, "logs", "--tail", "20", "camserver"), "setup_code=") {
			t.Fatal("no new setup code")
		}
	})
}

// phone does over the network what the Android app does.
func phone(t *testing.T, admin *client) {
	qr, _ := url.Parse(admin.json("POST", "/devices/pairing", map[string]any{}, 200)["qr"].(string))
	pin := qr.Query().Get("pin")
	c := &client{t, http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // the pin takes its place
		VerifyConnection: func(cs tls.ConnectionState) error {
			sum := sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if base64.RawURLEncoding.EncodeToString(sum[:]) != pin {
				t.Error("the pin in the QR code does not match the server")
			}
			return nil
		},
	}}}}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	id := c.json("POST", "/device/pair", map[string]any{"code": qr.Query().Get("code"), "name": "거실 폰", "public_key": pub}, 201)["device_id"].(string)

	pc := newPeer(t)
	track, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"}, "v", "p")
	pc.AddTrack(track)
	body := []byte(offer(t, pc))
	nonce := c.json("POST", "/device/challenge", map[string]any{"device_id": id}, 200)["nonce"].(string)
	sum := sha256.Sum256(device.Message("/api/v1/device/whip", id, nonce, body))
	sig, _ := ecdsa.SignASN1(rand.Reader, key, sum[:])
	code, b, _ := c.do("POST", "/device/whip", body, "application/sdp", map[string]string{"X-Device": id, "X-Nonce": nonce, "X-Signature": base64.StdEncoding.EncodeToString(sig)})
	if code != 201 {
		t.Fatalf("whip: %d %s", code, b)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(b)}); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		pay := &codecs.H264Payloader{}
		seq := uint16(0)
		for i := 0; ; i++ {
			unit := []byte{0, 0, 0, 1, 0x41, 1, 2, 3}
			if i%30 == 0 {
				unit = []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0x1f, 0, 0, 0, 1, 0x68, 1, 2, 3, 0, 0, 0, 1, 0x65, 9, 9, 9}
			}
			chunks := pay.Payload(1100, unit)
			for k, p := range chunks {
				seq++
				track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: uint32(i * 3000), Marker: k == len(chunks)-1}, Payload: p})
			}
			select {
			case <-stop:
				return
			case <-time.After(33 * time.Millisecond):
			}
		}
	}()
	eventually(t, "phone online", 10*time.Second, func() bool { return admin.status(id) == "online" })
	v := admin.watch(id)
	eventually(t, "video of the phone", 5*time.Second, func() bool { return v.packets.Load() > 10 })
	admin.json("DELETE", "/cameras/"+id, nil, 204)
	eventually(t, "the video of a deleted phone stops", 5*time.Second, func() bool { return !v.grows() })
}
