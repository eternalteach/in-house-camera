// Package rtspsource keeps one connection per IP camera open through go2rtc
// and writes what comes into a media.Stream.
package rtspsource

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/pion/rtp"

	"github.com/eternalteach/in-house-camera/server/internal/go2rtc"
	"github.com/eternalteach/in-house-camera/server/internal/media"
)

type Options struct {
	Go2rtc *go2rtc.Client
	Name   string // name inside go2rtc
	// Address returns the checked camera address. It is asked before each
	// connection, because a name can point somewhere else by then.
	Address func(context.Context) (string, error)
	Stream  *media.Stream
	MaxWait time.Duration // longest pause between tries, 30 s when zero
}

type Source struct {
	opt    Options
	cancel context.CancelFunc
	done   sync.WaitGroup

	mu  sync.Mutex
	err error
}

func Start(opt Options) *Source {
	if opt.MaxWait == 0 {
		opt.MaxWait = 30 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Source{opt: opt, cancel: cancel}
	s.done.Go(func() { s.run(ctx) })
	return s
}

// Stop disconnects the camera and makes go2rtc forget its address.
func (s *Source) Stop() {
	s.cancel()
	s.done.Wait()
}

// Err is why there is no connection, or nil.
func (s *Source) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *Source) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *Source) run(ctx context.Context) {
	defer s.forget()
	wait := time.Second
	for {
		began := time.Now()
		err := s.connect(ctx)
		s.opt.Stream.Stop()
		if ctx.Err() != nil {
			return
		}
		s.setErr(err)
		slog.Warn("camera disconnected", "camera", s.opt.Name, "reason", err)
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(wait, s.opt.MaxWait)):
		}
		wait = min(wait*2, s.opt.MaxWait)
	}
}

func (s *Source) forget() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.opt.Go2rtc.Delete(ctx, s.opt.Name); err != nil {
		// When go2rtc is down it has forgotten the camera anyway.
		slog.Warn("could not remove the camera from go2rtc", "camera", s.opt.Name, "reason", err)
	}
}

// connect returns when the connection ends.
func (s *Source) connect(ctx context.Context) error {
	if err := s.opt.Go2rtc.CheckVersion(ctx); err != nil {
		return err
	}
	address, err := s.opt.Address(ctx)
	if err != nil {
		return err
	}
	if err := s.opt.Go2rtc.Set(ctx, s.opt.Name, address); err != nil {
		return err
	}
	u, err := base.ParseURL(s.opt.Go2rtc.StreamURL(s.opt.Name))
	if err != nil {
		return errors.New("bad go2rtc address")
	}
	tcp := gortsplib.ProtocolTCP
	client := &gortsplib.Client{Scheme: u.Scheme, Host: u.Host, Protocol: &tcp, ReadTimeout: 10 * time.Second, WriteTimeout: 5 * time.Second}
	if err := client.Start(); err != nil {
		return err
	}
	defer client.Close()
	stopWatch := context.AfterFunc(ctx, client.Close)
	defer stopWatch()

	desc, _, err := client.Describe(u)
	if err != nil {
		return fmt.Errorf("the camera does not answer: %w", err)
	}
	if err := s.setup(client, desc); err != nil {
		return err
	}
	if _, err := client.Play(nil); err != nil {
		return err
	}
	s.setErr(nil)
	slog.Info("camera connected", "camera", s.opt.Name)
	return client.Wait()
}

func (s *Source) setup(client *gortsplib.Client, desc *description.Session) error {
	var f media.Format
	var params [][]byte
	var start []func() error

	var h264 *format.H264
	var h265 *format.H265
	if m := desc.FindFormat(&h264); m != nil {
		f.Video, params = media.H264, [][]byte{h264.SPS, h264.PPS}
		dec, err := h264.CreateDecoder()
		if err != nil {
			return err
		}
		start = append(start, func() error { return s.video(client, desc, m, h264, dec.Decode) })
	} else if m := desc.FindFormat(&h265); m != nil {
		f.Video, params = media.H265, [][]byte{h265.VPS, h265.SPS, h265.PPS}
		dec, err := h265.CreateDecoder()
		if err != nil {
			return err
		}
		start = append(start, func() error { return s.video(client, desc, m, h265, dec.Decode) })
	} else {
		return errors.New("the camera sends neither H.264 nor H.265")
	}

	var g711 *format.G711
	var opus *format.Opus
	if m := desc.FindFormat(&g711); m != nil && g711.SampleRate == 8000 && g711.ChannelCount == 1 {
		f.Audio = media.PCMA
		if g711.MULaw {
			f.Audio = media.PCMU
		}
		start = append(start, func() error { return s.audio(client, desc, m, g711) })
	} else if m := desc.FindFormat(&opus); m != nil {
		f.Audio = media.Opus
		start = append(start, func() error { return s.audio(client, desc, m, opus) })
	}

	s.opt.Stream.Start(f)
	s.opt.Stream.SetParams(params)
	for _, fn := range start {
		if err := fn(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Source) video(client *gortsplib.Client, desc *description.Session, m *description.Media, f format.Format, decode func(*rtp.Packet) ([][]byte, error)) error {
	if _, err := client.Setup(desc.BaseURL, m, 0, 0); err != nil {
		return err
	}
	client.OnPacketRTP(m, f, func(pkt *rtp.Packet) {
		pts, ok := client.PacketPTS(m, pkt)
		if !ok {
			return
		}
		// An error means the picture is not complete yet, or a packet was lost.
		if nalus, err := decode(pkt); err == nil {
			s.opt.Stream.WriteVideo(nalus, pts)
		}
	})
	return nil
}

func (s *Source) audio(client *gortsplib.Client, desc *description.Session, m *description.Media, f format.Format) error {
	if _, err := client.Setup(desc.BaseURL, m, 0, 0); err != nil {
		return err
	}
	client.OnPacketRTP(m, f, func(pkt *rtp.Packet) {
		if pts, ok := client.PacketPTS(m, pkt); ok && len(pkt.Payload) > 0 {
			s.opt.Stream.WriteAudio(pkt.Payload, pts)
		}
	})
	return nil
}
