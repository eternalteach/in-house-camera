package rtc

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/samplebuilder"

	"github.com/eternalteach/in-house-camera/server/internal/media"
)

// keyInterval is how often a phone is asked for a key frame. Phones send one
// only when asked, and new viewers start at a key frame (design 5.3).
const keyInterval = 2 * time.Second

// Publish takes the video of a camera phone. A phone that connects again
// replaces its earlier connection.
func (e *Engine) Publish(camera string, stream *media.Stream, offer string) (sdp string, err error) {
	e.EndPhone(camera)
	ctx, cancel := context.WithCancel(context.Background())
	// The gate makes sure that nothing is written after the end, so a late
	// packet of an old connection does not mix with the new one.
	g := &gate{stream: stream, open: true}
	p := &peer{Viewer: Viewer{Camera: camera}, phone: true, end: func() { cancel(); g.close() }}
	if err := e.add(e.publish, p); err != nil {
		cancel()
		return "", err
	}
	defer func() {
		if err != nil {
			e.remove(p)
		}
	}()
	if err := setOffer(p.pc, offer); err != nil {
		return "", err
	}
	format := media.Format{Video: media.H264}
	for _, t := range p.pc.GetTransceivers() {
		if t.Kind() == webrtc.RTPCodecTypeAudio {
			format.Audio = media.Opus
		}
	}
	p.pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		var err error
		if track.Kind() == webrtc.RTPCodecTypeAudio {
			err = readSound(track, g)
		} else {
			g.write(func(s *media.Stream) { s.Start(format) })
			go askForKeys(ctx, p.pc, track)
			err = readVideo(track, g, func() { askForKey(p.pc, track) })
		}
		slog.Info("phone track ended", "camera", camera, "reason", err)
	})
	return answer(p.pc)
}

type gate struct {
	mu     sync.Mutex
	open   bool
	stream *media.Stream
}

func (g *gate) write(fn func(*media.Stream)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open {
		fn(g.stream)
	}
}

func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open {
		g.open = false
		g.stream.Stop()
	}
}

func readVideo(track *webrtc.TrackRemote, g *gate, lost func()) error {
	if track.Codec().MimeType != webrtc.MimeTypeH264 {
		return fmt.Errorf("unexpected codec %s", track.Codec().MimeType)
	}
	// Puts packets back in order and waits a little for resent ones.
	builder := samplebuilder.New(256, &codecs.H264Packet{}, 90000, samplebuilder.WithMaxTimeDelay(300*time.Millisecond))
	var pts int64
	var last uint32
	first, broken := true, false
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return err
		}
		builder.Push(pkt)
		for sample := builder.Pop(); sample != nil; sample = builder.Pop() {
			if !first {
				pts += int64(int32(sample.PacketTimestamp - last))
			}
			last = sample.PacketTimestamp
			if sample.PrevDroppedPackets > 0 && !first {
				broken = true // later pictures build on the missing one
				lost()
			}
			first = false
			nalus := splitAnnexB(sample.Data)
			if broken && !hasIDR(nalus) {
				continue
			}
			broken = false
			g.write(func(s *media.Stream) { s.WriteVideo(nalus, pts) })
		}
	}
}

func readSound(track *webrtc.TrackRemote, g *gate) error {
	var pts int64
	var last uint32
	first := true
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return err
		}
		if len(pkt.Payload) == 0 {
			continue
		}
		if !first {
			pts += int64(int32(pkt.Timestamp - last))
		}
		first, last = false, pkt.Timestamp
		g.write(func(s *media.Stream) { s.WriteAudio(pkt.Payload, pts) })
	}
}

func askForKeys(ctx context.Context, pc *webrtc.PeerConnection, track *webrtc.TrackRemote) {
	tick := time.NewTicker(keyInterval)
	defer tick.Stop()
	for {
		askForKey(pc, track)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func askForKey(pc *webrtc.PeerConnection, track *webrtc.TrackRemote) {
	if err := pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}}); err != nil {
		slog.Debug("key frame request not sent", "reason", err)
	}
}

func splitAnnexB(b []byte) [][]byte {
	var out [][]byte
	for _, n := range bytes.Split(b, []byte{0, 0, 0, 1}) {
		if len(n) > 0 {
			out = append(out, n)
		}
	}
	return out
}

func hasIDR(nalus [][]byte) bool {
	for _, n := range nalus {
		if n[0]&0x1f == 5 {
			return true
		}
	}
	return false
}
