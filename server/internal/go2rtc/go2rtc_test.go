package go2rtc_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eternalteach/in-house-camera/server/internal/go2rtc"
	"github.com/eternalteach/in-house-camera/server/internal/go2rtc/go2rtctest"
	"github.com/eternalteach/in-house-camera/server/internal/testcam"
)

func TestVersionGate(t *testing.T) {
	for version, ok := range map[string]bool{
		"1.9.11": false, "1.9.9": false, "1.8.20": false, "1.9.12": true, "1.9.12+dev.abc": true, "1.10.0": true, "1.11.0": true, "2.0.0": true, "": false, "x": false,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"version":"` + version + `"}`))
		}))
		err := (&go2rtc.Client{API: srv.URL}).CheckVersion(context.Background())
		srv.Close()
		if ok != (err == nil) || !ok && !errors.Is(err, go2rtc.ErrTooOld) {
			t.Errorf("version %q: %v", version, err)
		}
	}
}

func TestUnreachable(t *testing.T) {
	if err := (&go2rtc.Client{API: "http://127.0.0.1:1"}).CheckVersion(context.Background()); err == nil || errors.Is(err, go2rtc.ErrTooOld) {
		t.Fatalf("got %v", err)
	}
}

func TestAgainstTheRealProgram(t *testing.T) {
	ctx := context.Background()
	proc := go2rtctest.Start(t)
	c := proc.Client
	if err := c.CheckVersion(ctx); err != nil {
		t.Fatal(err)
	}
	cam := testcam.Start(t, "127.0.0.1:0")
	if err := c.Set(ctx, "cam_a", cam.URL()); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Has(ctx, "cam_a"); err != nil || !ok {
		t.Fatalf("not registered: %v", err)
	}
	if err := c.Delete(ctx, "cam_a"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := c.Has(ctx, "cam_a"); ok {
		t.Fatal("still registered")
	}
	// The error text of a refused source must not repeat the password.
	if err := c.Set(ctx, "cam_b", "nonsense://u:hunter2-secret@x/"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(proc.ConfigPath); strings.Contains(string(b), "hunter2") {
		t.Fatal("the camera password was written to the config file")
	}

	res, err := http.Get(c.API + "/api/streams")
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a password: %v %v", res.StatusCode, err)
	}
	for _, path := range []string{"/api/config", "/api/exit", "/api/restart", "/api/log", "/api/webrtc", "/"} {
		req, _ := http.NewRequest("GET", c.API+path, nil)
		req.SetBasicAuth(c.User, c.Password)
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusNotFound {
			t.Errorf("%s is reachable: %v %v", path, res.StatusCode, err)
		}
	}
	for _, src := range []string{"exec:id", "echo:id", "ffmpeg:x", "onvif://127.0.0.1/", "expr:1"} {
		if err := c.Set(ctx, "bad", src); err == nil {
			t.Errorf("go2rtc took the source %s", src)
		}
	}
}
