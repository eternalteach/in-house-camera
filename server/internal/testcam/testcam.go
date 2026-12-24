// Package testcam is a pretend IP camera for tests: an RTSP server with a
// user name and password that repeats a two second clip.
package testcam

import (
	"bytes"
	_ "embed"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/gortsplib/v5/pkg/liberrors"
	"github.com/pion/rtp"
)

//go:embed clip.h264
var clip []byte

const (
	User     = "admin"
	Password = "hunter2-secret"
	fps      = 15
)

type Camera struct {
	Addr string // host:port

	srv     *gortsplib.Server
	stream  *gortsplib.ServerStream
	playing atomic.Int64
	ready   chan struct{} // closed when stream is set
	stop    chan struct{}
	wg      sync.WaitGroup
}

// URL is the address with the password, as a person would type it.
func (c *Camera) URL() string { return "rtsp://" + User + ":" + Password + "@" + c.Addr + "/stream1" }

// Connections is how many clients take the video right now.
func (c *Camera) Connections() int { return int(c.playing.Load()) }

// Start runs a camera for a test, on addr ("127.0.0.1:0" for any free port).
func Start(t testing.TB, addr string) *Camera {
	t.Helper()
	c, err := New(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)
	return c
}

// New runs a camera until Stop.
func New(addr string) (*Camera, error) {
	if _, port, _ := net.SplitHostPort(addr); port == "0" {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, err
		}
		addr = l.Addr().String()
		l.Close()
	}
	video := &format.H264{PayloadTyp: 96, PacketizationMode: 1}
	audio := &format.G711{PayloadTyp: 8, MULaw: false, SampleRate: 8000, ChannelCount: 1}
	desc := &description.Session{Medias: []*description.Media{
		{Type: description.MediaTypeVideo, Formats: []format.Format{video}},
		{Type: description.MediaTypeAudio, Formats: []format.Format{audio}},
	}}
	frames := split(clip)
	for _, n := range frames[0] {
		switch n[0] & 0x1f {
		case 7:
			video.SPS = n
		case 8:
			video.PPS = n
		}
	}
	c := &Camera{Addr: addr, ready: make(chan struct{}), stop: make(chan struct{})}
	c.srv = &gortsplib.Server{Handler: c, RTSPAddress: addr}
	if err := c.srv.Start(); err != nil {
		return nil, err
	}
	c.stream = &gortsplib.ServerStream{Server: c.srv, Desc: desc}
	if err := c.stream.Initialize(); err != nil {
		return nil, err
	}
	close(c.ready)
	c.wg.Add(1)
	go c.run(desc, video, frames)
	return c, nil
}

// Stop pulls the plug.
func (c *Camera) Stop() {
	select {
	case <-c.stop:
		return
	default:
	}
	close(c.stop)
	c.wg.Wait()
	c.stream.Close()
	c.srv.Close()
}

func (c *Camera) run(desc *description.Session, video *format.H264, frames [][][]byte) {
	defer c.wg.Done()
	enc, err := video.CreateEncoder()
	if err != nil {
		panic(err)
	}
	tick := time.NewTicker(time.Second / fps)
	defer tick.Stop()
	for i := 0; ; i++ {
		select {
		case <-c.stop:
			return
		case <-tick.C:
		}
		pkts, err := enc.Encode(frames[i%len(frames)])
		if err != nil {
			panic(err)
		}
		for _, p := range pkts {
			p.Timestamp += uint32(i * 90000 / fps)
			c.stream.WritePacketRTP(desc.Medias[0], p)
		}
		c.stream.WritePacketRTP(desc.Medias[1], &rtp.Packet{
			Header:  rtp.Header{Version: 2, PayloadType: 8, SequenceNumber: uint16(i), Timestamp: uint32(i * 8000 / fps), SSRC: 7},
			Payload: bytes.Repeat([]byte{0xd5}, 8000/fps),
		})
	}
}

// split cuts the clip into pictures. Each starts with an access unit delimiter.
func split(annexB []byte) [][][]byte {
	var out [][][]byte
	for _, n := range bytes.Split(bytes.ReplaceAll(annexB, []byte{0, 0, 0, 1}, []byte{0, 0, 1}), []byte{0, 0, 1}) {
		if len(n) == 0 {
			continue
		}
		if n[0]&0x1f == 9 {
			out = append(out, nil)
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], n)
	}
	return out
}

func (c *Camera) check(conn *gortsplib.ServerConn, req *base.Request) *base.Response {
	<-c.ready
	if !conn.VerifyCredentials(req, User, Password) {
		return &base.Response{StatusCode: base.StatusUnauthorized}
	}
	return nil
}

func (c *Camera) OnDescribe(ctx *gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if res := c.check(ctx.Conn, ctx.Request); res != nil {
		return res, nil, liberrors.ErrServerAuth{}
	}
	return &base.Response{StatusCode: base.StatusOK}, c.stream, nil
}

func (c *Camera) OnSetup(ctx *gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if res := c.check(ctx.Conn, ctx.Request); res != nil {
		return res, nil, liberrors.ErrServerAuth{}
	}
	return &base.Response{StatusCode: base.StatusOK}, c.stream, nil
}

func (c *Camera) OnPlay(ctx *gortsplib.ServerHandlerOnPlayCtx) (*base.Response, error) {
	if ctx.Session.UserData() != nil {
		return nil, errors.New("already playing")
	}
	ctx.Session.SetUserData(true)
	c.playing.Add(1)
	return &base.Response{StatusCode: base.StatusOK}, nil
}

func (c *Camera) OnSessionClose(ctx *gortsplib.ServerHandlerOnSessionCloseCtx) {
	if ctx.Session.UserData() != nil {
		c.playing.Add(-1)
	}
}
