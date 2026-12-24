package secret

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSealedValueNeedsTheSameKeyAndContext(t *testing.T) {
	dir := t.TempDir()
	box, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sealed := box.Seal([]byte("rtsp://admin:hunter2@cam"), "camera:1")
	if bytes.Contains(sealed, []byte("hunter2")) {
		t.Fatal("the sealed value shows the password")
	}
	again, err := Open(dir) // as after a restart
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := again.Unseal(sealed, "camera:1"); err != nil || string(plain) != "rtsp://admin:hunter2@cam" {
		t.Fatalf("got %q, %v", plain, err)
	}
	if _, err := again.Unseal(sealed, "camera:2"); err == nil {
		t.Fatal("a value moved to another row was accepted")
	}
	if _, err := again.Unseal(sealed[:5], "camera:1"); err == nil {
		t.Fatal("a cut value was accepted")
	}
	other, _ := Open(t.TempDir())
	if _, err := other.Unseal(sealed, "camera:1"); err == nil {
		t.Fatal("another server's key opened it")
	}
	info, err := os.Stat(filepath.Join(dir, "master.key"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v, %v", info.Mode(), err)
	}
}

func TestADamagedKeyFileIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.key")
	os.WriteFile(path, []byte("short"), 0o600)
	if _, err := Open(dir); err == nil {
		t.Fatal("a damaged key was accepted")
	}
	if b, _ := os.ReadFile(path); string(b) != "short" {
		t.Fatal("the key file was overwritten: every saved secret would be lost")
	}
}
