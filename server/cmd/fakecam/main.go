// fakecam is a pretend IP camera for trying the server without a real one:
//
//	go run ./cmd/fakecam 0.0.0.0:554
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/eternalteach/in-house-camera/server/internal/testcam"
)

func main() {
	addr := "0.0.0.0:8554"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	cam, err := testcam.New(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakecam:", err)
		os.Exit(1)
	}
	defer cam.Stop()
	fmt.Printf("rtsp://%s:%s@%s/stream1\n", testcam.User, testcam.Password, addr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	<-ctx.Done()
}
