package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

func settings(t *testing.T) map[string]string {
	return map[string]string{
		"CAMSERVER_ADMIN_LISTEN": "127.0.0.1", "CAMSERVER_CAMERA_SUBNETS": "192.168.0.0/24",
		"CAMSERVER_HTTPS_PORT": freePort(t), "CAMSERVER_MEDIA_PORT": freePort(t),
		"CAMSERVER_DATA_DIR": t.TempDir(), "CAMSERVER_IPC_DIR": t.TempDir(), "CAMSERVER_GO2RTC_URL": "http://127.0.0.1:1",
	}
}

func getenv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestStartsServesAndStops(t *testing.T) {
	env := settings(t)
	var log safeBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{}, getenv(env), &log) }()
	t.Cleanup(cancel)

	var pool *x509.CertPool
	url := "https://127.0.0.1:" + env["CAMSERVER_HTTPS_PORT"]
	var res *http.Response
	for range 100 {
		time.Sleep(30 * time.Millisecond)
		pem, err := os.ReadFile(filepath.Join(env["CAMSERVER_DATA_DIR"], "public", "ca.crt"))
		if err != nil {
			continue
		}
		pool = x509.NewCertPool()
		pool.AppendCertsFromPEM(pem)
		c := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
		if res, err = c.Get(url + "/"); err == nil {
			break
		}
	}
	if res == nil {
		t.Fatalf("no answer. Log:\n%s", log.String())
	}
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(body), "<!doctype html>") {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	for _, want := range []string{url, "setup_code", "ca_sha256", "ca.crt"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log does not mention %q:\n%s", want, log.String())
		}
	}
	if err := run(context.Background(), []string{"healthcheck"}, getenv(env), io.Discard); err != nil {
		t.Errorf("healthcheck: %v", err)
	}
	if _, err := tls.Dial("tcp", url[len("https://"):], &tls.Config{RootCAs: pool, MaxVersion: tls.VersionTLS12}); err == nil {
		t.Error("TLS 1.2 was accepted")
	}

	// A second server on the same port says which port is taken.
	again := settings(t)
	again["CAMSERVER_HTTPS_PORT"] = env["CAMSERVER_HTTPS_PORT"]
	if err := run(context.Background(), nil, getenv(again), io.Discard); err == nil || !strings.Contains(err.Error(), env["CAMSERVER_HTTPS_PORT"]) || !strings.Contains(err.Error(), "CAMSERVER_HTTPS_PORT") {
		t.Errorf("port in use: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	if err := run(context.Background(), []string{"healthcheck"}, getenv(env), io.Discard); err == nil {
		t.Error("healthcheck passes without a server")
	}
}

func TestSaysWhyTheDataFolderDoesNotWork(t *testing.T) {
	env := settings(t)
	env["CAMSERVER_DATA_DIR"] = filepath.Join(t.TempDir(), "missing")
	err := run(context.Background(), nil, getenv(env), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("got %v", err)
	}
	if os.Getuid() == 0 {
		return // root can write anywhere; the container test covers this
	}
	dir := t.TempDir()
	os.Chmod(dir, 0o500)
	env["CAMSERVER_DATA_DIR"] = dir
	if err := run(context.Background(), nil, getenv(env), io.Discard); err == nil || !strings.Contains(err.Error(), "user") {
		t.Fatalf("got %v", err)
	}
}

func TestUnknownCommand(t *testing.T) {
	if err := run(context.Background(), []string{"dance"}, getenv(settings(t)), io.Discard); err == nil {
		t.Fatal("accepted")
	}
}
