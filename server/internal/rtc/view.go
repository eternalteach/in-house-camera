package rtc

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"

	"github.com/eternalteach/in-house-camera/server/internal/media"
)

// payloadSize keeps packets small enough for a WireGuard tunnel (design 6.2).
const payloadSize = 1100

// View connects a browser to a stream and returns the answer for it.
func (e *Engine) View(v Viewer, stream *media.Stream, offer string) (id, sdp string, err error) {
	if !strings.Contains(offer, "m=video") {
		return "", "", ErrBadOffer
	}
	format := stream.Format()
	if format.Video == "" {
		return "", "", ErrOffline
	}
	if !strings.Contains(offer, string(format.Video)+"/90000") {
		return "", "", ErrCodec
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &peer{Viewer: v, end: cancel}
	if err := e.add(e.view, p); err != nil {
		cancel()
		return "", "", err
	}
	defer func() {
		if err != nil {
			e.remove(p)
		}
	}()

	video, err := newTrack(format.Video, "video")
	if err != nil {
		return "", "", err
	}
	var audio *webrtc.TrackLocalStaticRTP
	if format.Audio != "" && strings.Contains(offer, "m=audio") {
		if audio, err = newTrack(format.Audio, "audio"); err != nil {
			return "", "", err
		}
	}
	if err := setOffer(p.pc, offer); err != nil {
		return "", "", err
	}
	for _, t := range []*webrtc.TrackLocalStaticRTP{video, audio} {
		if t == nil {
			continue
		}
		sender, err := p.pc.AddTrack(t)
		if err != nil {
			return "", "", err
		}
		go drain(sender) // resending lost packets only works while someone reads
	}
	var once sync.Once
	p.pc.OnICEConnectionStateChange(func(s webrtc.ICEConnectionState) {
		if s == webrtc.ICEConnectionStateConnected {
			once.Do(func() {
				go func() {
					send(ctx, p.pc, stream, format.Video, video, audio)
					e.remove(p)
				}()
			})
		}
	})
	sdp, err = answer(p.pc)
	return p.id, sdp, err
}

func newTrack(c media.Codec, id string) (*webrtc.TrackLocalStaticRTP, error) {
	return webrtc.NewTrackLocalStaticRTP(capabilities[c], id, "camera")
}

func drain(sender *webrtc.RTPSender) {
	buf := make([]byte, 1500)
	for {
		if _, _, err := sender.Read(buf); err != nil {
			return
		}
	}
}

func send(ctx context.Context, pc *webrtc.PeerConnection, stream *media.Stream, codec media.Codec, video, audio *webrtc.TrackLocalStaticRTP) {
	// Pictures sent before the encryption is ready would be lost, and with
	// them the key frame.
	if !waitConnected(ctx, pc) {
		return
	}
	sub := stream.Subscribe()
	defer sub.Close()
	v := newWriter(video, payloaderFor(codec), 90000)
	var a *writer
	if audio != nil {
		a = newWriter(audio, nil, capabilities[stream.Format().Audio].ClockRate)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.Gone():
			return
		case f := <-sub.Frames():
			var err error
			if f.Audio == nil {
				err = v.video(f)
			} else if a != nil {
				err = a.sound(f)
			}
			if err != nil {
				slog.Info("viewer left", "reason", err)
				return
			}
		}
	}
}

func waitConnected(ctx context.Context, pc *webrtc.PeerConnection) bool {
	ready := make(chan struct{})
	var once sync.Once
	dtls := pc.SCTP().Transport()
	dtls.OnStateChange(func(s webrtc.DTLSTransportState) {
		if s == webrtc.DTLSTransportStateConnected {
			once.Do(func() { close(ready) })
		}
	})
	if dtls.State() == webrtc.DTLSTransportStateConnected {
		return true
	}
	select {
	case <-ready:
		return true
	case <-ctx.Done():
		return false
	}
}

func payloaderFor(c media.Codec) rtp.Payloader {
	if c == media.H265 {
		return &codecs.H265Payloader{}
	}
	return &codecs.H264Payloader{}
}

type writer struct {
	track *webrtc.TrackLocalStaticRTP
	pay   rtp.Payloader
	clock int64

	seq     uint16
	time    uint32
	lastPTS int64
	started bool
}

func newWriter(t *webrtc.TrackLocalStaticRTP, pay rtp.Payloader, clock uint32) *writer {
	return &writer{track: t, pay: pay, clock: int64(clock), seq: uint16(rand.Uint32()), time: rand.Uint32()}
}

// advance turns camera time into the time of this viewer. Pictures from before
// the viewer joined are squeezed together so the browser shows the newest one
// at once, and a camera that starts again does not make time jump.
func (w *writer) advance(f *media.Frame) {
	step := f.PTS - w.lastPTS
	if !w.started {
		step = 0
	} else if f.Cached {
		step = min(step, w.clock/1000)
	}
	if step < 0 || step > w.clock {
		step = w.clock / 30
	}
	if w.started && step == 0 {
		step = 1
	}
	w.started, w.lastPTS = true, f.PTS
	w.time += uint32(step)
}

func (w *writer) video(f *media.Frame) error {
	w.advance(f)
	var annexB []byte
	for _, n := range f.NALUs {
		annexB = append(append(annexB, 0, 0, 0, 1), n...)
	}
	chunks := w.pay.Payload(payloadSize, annexB)
	for i, c := range chunks {
		if err := w.write(c, i == len(chunks)-1); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) sound(f *media.Frame) error {
	w.advance(f)
	return w.write(f.Audio, false)
}

func (w *writer) write(payload []byte, marker bool) error {
	w.seq++
	return w.track.WriteRTP(&rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: w.seq, Timestamp: w.time, Marker: marker},
		Payload: payload,
	})
}
