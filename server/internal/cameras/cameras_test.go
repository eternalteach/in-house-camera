package cameras

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/camaddr"
	"github.com/eternalteach/in-house-camera/server/internal/go2rtc/go2rtctest"
	"github.com/eternalteach/in-house-camera/server/internal/rtc"
	"github.com/eternalteach/in-house-camera/server/internal/secret"
	"github.com/eternalteach/in-house-camera/server/internal/store"
	"github.com/eternalteach/in-house-camera/server/internal/testcam"
)

func setup(t *testing.T, dir string, proc *go2rtctest.Process) *Manager {
	t.Helper()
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
	m := New(Options{Store: st, Engine: engine, Go2rtc: proc.Client, Now: time.Now,
		// The pretend camera is on this computer, which the real rules refuse.
		Check: func(_ context.Context, raw string) (string, error) {
			if raw == "exec:id" {
				return "", camaddr.ErrScheme
			}
			return raw, nil
		}})
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); engine.Close(); st.Close() })
	return m
}

func status(m *Manager, id string) Status {
	for _, c := range m.List() {
		if c.ID == id {
			return c.Status
		}
	}
	return "missing"
}

func waitStatus(t *testing.T, m *Manager, id string, want Status) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if status(m, id) == want {
			return
		}
	}
	t.Fatalf("status %s, want %s", status(m, id), want)
}

func TestAddSwitchOffRestartAndSwitchOn(t *testing.T) {
	proc, cam, dir := go2rtctest.Start(t), testcam.Start(t, "127.0.0.1:0"), t.TempDir()
	m := setup(t, dir, proc)
	if _, err := m.AddRTSP(context.Background(), "x", "exec:id"); !errors.Is(err, camaddr.ErrScheme) {
		t.Fatalf("got %v", err)
	}
	id, err := m.AddRTSP(context.Background(), "현관", cam.URL())
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, id, Online)

	if err := m.SetEnabled(id, false); err != nil {
		t.Fatal(err)
	}
	if status(m, id) != Disabled {
		t.Fatalf("status %s", status(m, id))
	}
	if _, _, err := m.View(rtc.Viewer{Session: "s", Camera: id}, "v=0\r\nm=video"); !errors.Is(err, rtc.ErrOffline) {
		t.Fatalf("a camera that is off was shown: %v", err)
	}
	for end := time.Now().Add(5 * time.Second); cam.Connections() > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still connected to a camera that is off")
		}
	}

	m.Close() // as when the server restarts
	m2 := setup(t, dir, proc)
	time.Sleep(300 * time.Millisecond)
	if status(m2, id) != Disabled || cam.Connections() != 0 {
		t.Fatalf("after a restart: %s, %d connections", status(m2, id), cam.Connections())
	}
	if err := m2.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m2, id, Online)
	cam.Stop()
	waitStatus(t, m2, id, Offline)
	if err := m2.Delete(id); err != nil {
		t.Fatal(err)
	}
	if status(m2, id) != "missing" {
		t.Fatal("still listed")
	}
	if err := m2.Delete(id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestPhones(t *testing.T) {
	proc := &go2rtctest.Process{}
	m := setup(t, t.TempDir(), proc)
	id, err := m.AddPhone("거실 폰", []byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	if status(m, id) != Offline || string(m.PhoneKey(id)) != "key" {
		t.Fatalf("%s %q", status(m, id), m.PhoneKey(id))
	}
	if err := m.SetEnabled(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Publish(id, "v=0\r\nm=video"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("a phone that is off could send: %v", err)
	}
	if err := m.Delete(id); err != nil {
		t.Fatal(err)
	}
	if m.PhoneKey(id) != nil {
		t.Fatal("a deleted phone still has a key")
	}
	if _, err := m.Publish(id, "v=0\r\nm=video"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a deleted phone could send: %v", err)
	}
}
