// Package go2rtctest runs a real go2rtc for tests.
package go2rtctest

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/go2rtc"
)

// Process is a real go2rtc started for a test.
type Process struct {
	Client     *go2rtc.Client
	ConfigPath string
	cmd        *exec.Cmd
	args       []string
}

// Start runs the go2rtc on the PATH with the settings the containers
// use. Install it with: go install github.com/AlexxIT/go2rtc@v1.11.0
func Start(t testing.TB) *Process {
	t.Helper()
	dir := t.TempDir()
	user, password, err := go2rtc.WriteCredentials(dir)
	if err != nil {
		t.Fatal(err)
	}
	api, rtsp := freePort(t), freePort(t)
	p := &Process{
		Client:     &go2rtc.Client{API: "http://" + api, RTSP: rtsp, User: user, Password: password},
		ConfigPath: filepath.Join(dir, "go2rtc.yaml"),
	}
	p.args = []string{"-config", p.ConfigPath, "-config", fmt.Sprintf(go2rtc.SafeConfig, api, rtsp)}
	p.Run(t)
	t.Cleanup(p.Kill)
	return p
}

// Run starts the program and waits until it answers.
func (p *Process) Run(t testing.TB) {
	t.Helper()
	p.cmd = exec.Command("go2rtc", p.args...)
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("this test needs go2rtc: %v", err)
	}
	for range 100 {
		if p.Client.CheckVersion(context.Background()) == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("go2rtc did not start")
}

func (p *Process) Kill() {
	if p.cmd != nil {
		p.cmd.Process.Kill()
		p.cmd.Wait()
		p.cmd = nil
	}
}

func freePort(t testing.TB) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}
