package rtc

import (
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"

	"github.com/eternalteach/in-house-camera/server/internal/media"
)

func engine(t *testing.T) *Engine {
	t.Helper()
	e, err := New([]netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:0")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

// browser is a WebRTC client that counts what it gets.
type browser struct {
	pc      *webrtc.PeerConnection
	packets atomic.Int64
	audio   atomic.Int64
	nals    chan byte
	stamps  chan uint32
}

func newClient(t *testing.T) *webrtc.PeerConnection {
	t.Helper()
	var se webrtc.SettingEngine
	se.SetIncludeLoopbackCandidate(true)
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

func offerOf(t *testing.T, pc *webrtc.PeerConnection) string {
	t.Helper()
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-done
	return pc.LocalDescription().SDP
}

func watch(t *testing.T, e *Engine, session, camera string, s *media.Stream) (*browser, string) {
	t.Helper()
	b := &browser{pc: newClient(t), nals: make(chan byte, 1000), stamps: make(chan uint32, 1000)}
	for _, kind := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeVideo, webrtc.RTPCodecTypeAudio} {
		b.pc.AddTransceiverFromKind(kind, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	}
	b.pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		depack := codecs.H264Packet{IsAVC: true}
		for {
			p, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			if tr.Kind() == webrtc.RTPCodecTypeAudio {
				b.audio.Add(1)
				continue
			}
			b.packets.Add(1)
			if out, err := depack.Unmarshal(p.Payload); err == nil && len(out) > 4 {
				select {
				case b.nals <- out[4] & 0x1f:
				default:
				}
			}
			if p.Marker {
				select {
				case b.stamps <- p.Timestamp:
				default:
				}
			}
		}
	})
	id, answer, err := e.View(Viewer{Session: session, Camera: camera}, s, offerOf(t, b.pc))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	return b, id
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

// stopsWithin checks that nothing arrives any more, well inside the 5 seconds
// that the design allows.
func stopsWithin(t *testing.T, b *browser) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	n := b.packets.Load()
	time.Sleep(300 * time.Millisecond)
	if got := b.packets.Load(); got != n {
		t.Fatalf("video goes on after the end: %d more packets", got-n)
	}
}

// camera writes pictures until the test ends.
func camera(t *testing.T) *media.Stream {
	s := media.NewStream(time.Now)
	s.Start(media.Format{Video: media.H264, Audio: media.PCMA})
	stop := make(chan struct{})
	done := make(chan struct{})
	big := make([]byte, 5000) // needs several packets
	big[0] = 0x65
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			if i%15 == 0 {
				s.WriteVideo([][]byte{{0x67, 0x42, 0, 0x1f}, {0x68, 1, 2, 3}, big}, int64(i)*6000)
			} else {
				s.WriteVideo([][]byte{{0x41, 1, 2, 3}}, int64(i)*6000)
			}
			s.WriteAudio(make([]byte, 160), int64(i)*160)
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })
	return s
}

func TestViewerGetsVideoAndSound(t *testing.T) {
	e, s := engine(t), camera(t)
	b, _ := watch(t, e, "s1", "c1", s)
	select {
	case n := <-b.nals:
		if n != 7 && n != 24 { // SPS, alone or packed with PPS
			t.Fatalf("the first unit has type %d: the browser cannot start", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no video")
	}
	eventually(t, "sound", func() bool { return b.audio.Load() > 3 })
	var last uint32
	for i := range 30 {
		ts := <-b.stamps
		if i > 0 && (ts-last == 0 || ts-last > 6000) {
			t.Fatalf("time jumps by %d", int32(ts-last))
		}
		last = ts
	}
}

func TestEndingASessionCutsItsVideoOnly(t *testing.T) {
	e, s := engine(t), camera(t)
	stolen, _ := watch(t, e, "stolen", "c1", s)
	other, _ := watch(t, e, "other", "c1", s)
	eventually(t, "both watch", func() bool { return stolen.packets.Load() > 5 && other.packets.Load() > 5 })
	e.EndSession("stolen")
	stopsWithin(t, stolen)
	n := other.packets.Load()
	eventually(t, "the other viewer goes on", func() bool { return other.packets.Load() > n+5 })
	if e.Viewers("c1") != 1 {
		t.Fatalf("%d viewers left", e.Viewers("c1"))
	}
}

func TestEndingACameraOrOneViewer(t *testing.T) {
	e, s := engine(t), camera(t)
	a, id := watch(t, e, "s1", "c1", s)
	b, _ := watch(t, e, "s1", "c1", s)
	c, _ := watch(t, e, "s1", "c2", s)
	eventually(t, "all watch", func() bool { return a.packets.Load() > 5 && b.packets.Load() > 5 && c.packets.Load() > 5 })
	if e.EndViewer("another session", id) {
		t.Fatal("a session ended the viewer of another one")
	}
	if !e.EndViewer("s1", id) {
		t.Fatal("not found")
	}
	stopsWithin(t, a)
	e.EndCamera("c1")
	stopsWithin(t, b)
	n := c.packets.Load()
	eventually(t, "the other camera goes on", func() bool { return c.packets.Load() > n+5 })
}

func TestBadOffersAndOfflineCameras(t *testing.T) {
	e, s := engine(t), camera(t)
	for _, sdp := range []string{"", "nonsense", "v=0\r\n"} {
		if _, _, err := e.View(Viewer{}, s, sdp); !errors.Is(err, ErrBadOffer) {
			t.Errorf("offer %q: %v", sdp, err)
		}
	}
	if _, _, err := e.View(Viewer{}, media.NewStream(time.Now), offerOf(t, newClientRecv(t))); !errors.Is(err, ErrOffline) {
		t.Errorf("offline camera: %v", err)
	}
	if n := e.Viewers(""); n != 0 {
		t.Errorf("%d viewers left behind", n)
	}
}

func newClientRecv(t *testing.T) *webrtc.PeerConnection {
	pc := newClient(t)
	pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	return pc
}

// phone sends video the way the Android app does.
func phone(t *testing.T, e *Engine, camera string, s *media.Stream) (pc *webrtc.PeerConnection, keyRequests *atomic.Int64) {
	t.Helper()
	pc = newClient(t)
	track, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"}, "v", "phone")
	sender, err := pc.AddTrack(track)
	if err != nil {
		t.Fatal(err)
	}
	keyRequests = &atomic.Int64{}
	go func() {
		for {
			pkts, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			keyRequests.Add(int64(len(pkts)))
		}
	}()
	answer, err := e.Publish(camera, s, offerOf(t, pc))
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		pay := codecs.H264Payloader{}
		seq := uint16(0)
		for i := 0; ; i++ {
			annexB := []byte{0, 0, 0, 1, 0x41, 1, 2, 3}
			if i%15 == 0 {
				annexB = append([]byte{0, 0, 0, 1, 0x67, 0x42, 0, 0x1f, 0, 0, 0, 1, 0x68, 1, 2, 3, 0, 0, 0, 1, 0x65}, make([]byte, 4000)...)
				for j := range annexB[21:] {
					annexB[21+j] = 0x55
				}
			}
			chunks := pay.Payload(1100, annexB)
			for k, c := range chunks {
				seq++
				track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: uint32(i * 6000), Marker: k == len(chunks)-1}, Payload: c})
			}
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	return pc, keyRequests
}

func TestPhoneToViewer(t *testing.T) {
	e := engine(t)
	s := media.NewStream(time.Now)
	_, keys := phone(t, e, "p1", s)
	eventually(t, "pictures from the phone", func() bool { return !s.LastFrame().IsZero() })
	eventually(t, "a key frame request", func() bool { return keys.Load() > 0 }) // phones send one only when asked
	b, _ := watch(t, e, "s1", "p1", s)
	eventually(t, "video", func() bool { return b.packets.Load() > 20 })
	select {
	case n := <-b.nals:
		if n != 7 && n != 24 {
			t.Fatalf("first unit %d", n)
		}
	default:
		t.Fatal("no unit")
	}
}

func TestAPhoneThatConnectsAgainReplacesItself(t *testing.T) {
	e := engine(t)
	s := media.NewStream(time.Now)
	first, _ := phone(t, e, "p1", s)
	eventually(t, "first", func() bool { return !s.LastFrame().IsZero() })
	phone(t, e, "p1", s)
	eventually(t, "the first connection to close", func() bool {
		st := first.ConnectionState()
		return st == webrtc.PeerConnectionStateClosed || st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateDisconnected
	})
	eventually(t, "pictures from the second", func() bool { return time.Since(s.LastFrame()) < 200*time.Millisecond })
	time.Sleep(300 * time.Millisecond) // the late end of the first must not stop the second
	if s.LastFrame().IsZero() || time.Since(s.LastFrame()) > 200*time.Millisecond {
		t.Fatal("the old connection stopped the new one")
	}
	e.EndPhone("p1")
	if !s.LastFrame().IsZero() {
		t.Fatal("still has pictures after the phone was cut")
	}
	time.Sleep(200 * time.Millisecond)
	if !s.LastFrame().IsZero() {
		t.Fatal("the phone still sends")
	}
}
