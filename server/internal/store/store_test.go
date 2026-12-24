package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/secret"
)

func openTest(t *testing.T, dir string) *Store {
	t.Helper()
	box, err := secret.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "cam.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCamerasSurviveARestartAndHideTheirPassword(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir)
	cam := Camera{ID: "c1", Kind: KindRTSP, Name: "현관", URL: "rtsp://admin:hunter2@192.168.0.31/s", Enabled: true}
	if err := s.AddCamera(cam); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCameraEnabled("c1", false); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = openTest(t, dir)
	got, err := s.Cameras()
	cam.Enabled = false
	if err != nil || len(got) != 1 || got[0].ID != cam.ID || got[0].URL != cam.URL || got[0].Enabled || got[0].Name != "현관" {
		t.Fatalf("got %+v, %v", got, err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "cam.db*"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("hunter2")) {
			t.Errorf("%s holds the camera password in the clear", f)
		}
	}
	if err := s.DeleteCamera("c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCamera("c1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting twice: %v", err)
	}
	if err := s.SetCameraEnabled("c1", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("enabling a missing camera: %v", err)
	}
}

func TestOwnerIsMadeOnceAndATOTPStepIsSpentOnce(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir)
	if _, err := s.Owner(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a new store has an owner: %v", err)
	}
	if err := s.CreateOwner(Owner{Username: "gb", PasswordHash: "h", TOTPSecret: []byte("secret-bytes-here")}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateOwner(Owner{Username: "intruder", PasswordHash: "h", TOTPSecret: []byte("x")}); err == nil {
		t.Fatal("a second owner was made")
	}
	// Two requests with the same code at the same moment: one wins.
	if ok, err := s.SpendTOTPStep(100); err != nil || !ok {
		t.Fatalf("first use: %v %v", ok, err)
	}
	if ok, _ := s.SpendTOTPStep(100); ok {
		t.Fatal("the step was spent twice")
	}
	o, err := s.Owner()
	if err != nil || o.Username != "gb" || string(o.TOTPSecret) != "secret-bytes-here" || o.TOTPLastStep != 100 {
		t.Fatalf("got %+v, %v", o, err)
	}
	if err := s.ResetLogin(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Owner(); !errors.Is(err, ErrNotFound) {
		t.Fatal("the owner is still there after a reset")
	}
}

func TestSessions(t *testing.T) {
	s := openTest(t, t.TempDir())
	now := time.Unix(1_800_000_000, 0)
	if err := s.AddSession(Session{ID: "s1", CreatedAt: now, ExpiresAt: now.Add(time.Hour), UserAgent: "ua", Address: "192.168.0.7"}, []byte("hash")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SessionByTokenHash([]byte("hash"), now.Add(time.Hour-time.Second)); err != nil || got.ID != "s1" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := s.SessionByTokenHash([]byte("hash"), now.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an expired session works: %v", err)
	}
	if list, err := s.Sessions(now); err != nil || len(list) != 1 || list[0].Address != "192.168.0.7" {
		t.Fatalf("got %+v, %v", list, err)
	}
	if err := s.DeleteSession("s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByTokenHash([]byte("hash"), now); !errors.Is(err, ErrNotFound) {
		t.Fatal("a deleted session works")
	}
}
