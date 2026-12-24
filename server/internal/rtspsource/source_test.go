package rtspsource

import (
	"context"
	"testing"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/go2rtc/go2rtctest"
	"github.com/eternalteach/in-house-camera/server/internal/media"
	"github.com/eternalteach/in-house-camera/server/internal/testcam"
)

func waitFor(t *testing.T, what string, limit time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func fresh(s *media.Stream) func() bool {
	return func() bool { return time.Since(s.LastFrame()) < time.Second }
}

func TestCameraThroughGo2rtc(t *testing.T) {
	proc := go2rtctest.Start(t)
	cam := testcam.Start(t, "127.0.0.1:0")
	stream := media.NewStream(time.Now)
	src := Start(Options{Go2rtc: proc.Client, Name: "cam_x", Address: func(context.Context) (string, error) { return cam.URL(), nil }, Stream: stream, MaxWait: 300 * time.Millisecond})
	defer src.Stop()

	waitFor(t, "first picture", 10*time.Second, fresh(stream))
	if f := stream.Format(); f.Video != media.H264 || f.Audio != media.PCMA {
		t.Fatalf("format %+v", f)
	}
	a, b := stream.Subscribe(), stream.Subscribe()
	defer a.Close()
	defer b.Close()
	for _, sub := range []*media.Subscription{a, b} {
		if f := <-sub.Frames(); !f.Key || len(f.NALUs) < 3 {
			t.Fatalf("first frame %+v", f)
		}
	}
	if n := cam.Connections(); n != 1 {
		t.Fatalf("%d connections to the camera for two viewers, want 1", n)
	}

	// go2rtc starts again: it has forgotten the camera.
	proc.Kill()
	waitFor(t, "pictures to stop", 5*time.Second, func() bool { return !fresh(stream)() })
	proc.Run(t)
	waitFor(t, "pictures after a go2rtc restart", 15*time.Second, fresh(stream))

	// The camera loses power and comes back.
	addr := cam.Addr
	cam.Stop()
	waitFor(t, "pictures to stop", 5*time.Second, func() bool { return !fresh(stream)() })
	cam = testcam.Start(t, addr)
	waitFor(t, "pictures after a camera restart", 30*time.Second, fresh(stream))

	src.Stop()
	waitFor(t, "camera connection to close", 5*time.Second, func() bool { return cam.Connections() == 0 })
	if ok, err := proc.Client.Has(context.Background(), "cam_x"); err != nil || ok {
		t.Fatalf("go2rtc still knows the camera: %v %v", ok, err)
	}
}
