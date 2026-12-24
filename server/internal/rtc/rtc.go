// Package rtc is the WebRTC side of the server: it sends camera streams to
// browsers and takes the video of camera phones. The server ends every
// connection itself, so it can cut a viewer at once when a session ends
// (design 7.3).
package rtc

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"

	"github.com/eternalteach/in-house-camera/server/internal/media"
)

var (
	ErrBadOffer = errors.New("the WebRTC offer is not valid")
	ErrOffline  = errors.New("the camera sends no video")
	ErrCodec    = errors.New("this browser cannot show the video format of the camera")
	ErrBusy     = errors.New("too many connections")
)

const (
	maxPeers       = 64
	connectTimeout = 15 * time.Second
	h264Fmtp       = "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"
)

type Viewer struct{ Session, Camera string }

type peer struct {
	id    string
	pc    *webrtc.PeerConnection
	phone bool
	Viewer
	end func() // runs once, after the peer is out of the list
}

type Engine struct {
	view, publish *webrtc.API
	mux           *ice.MultiUDPMuxDefault

	mu    sync.Mutex
	peers map[string]*peer
}

// New opens one UDP port per address. All video uses these ports.
func New(addrs []netip.AddrPort) (*Engine, error) {
	var muxes []ice.UDPMux
	for _, a := range addrs {
		conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(a))
		if err != nil {
			for _, m := range muxes {
				m.Close()
			}
			return nil, fmt.Errorf("video port: %w", err)
		}
		muxes = append(muxes, ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: conn}))
	}
	e := &Engine{mux: ice.NewMultiUDPMuxDefault(muxes...), peers: map[string]*peer{}}

	var se webrtc.SettingEngine
	se.SetICEUDPMux(e.mux)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetIncludeLoopbackCandidate(true) // only addresses given to New are offered
	se.SetLite(true)                     // the server has a fixed address: the other side connects
	var err error
	if e.view, err = newAPI(se, true); err != nil {
		return nil, err
	}
	e.publish, err = newAPI(se, false)
	return e, err
}

func newAPI(se webrtc.SettingEngine, viewer bool) (*webrtc.API, error) {
	video := []webrtc.RTPCodecParameters{{RTPCodecCapability: h264, PayloadType: 102}}
	audio := []webrtc.RTPCodecParameters{{RTPCodecCapability: opus, PayloadType: 111}}
	if viewer {
		video = append(video, webrtc.RTPCodecParameters{RTPCodecCapability: h265, PayloadType: 104})
		audio = append(audio,
			webrtc.RTPCodecParameters{RTPCodecCapability: pcmu, PayloadType: 0},
			webrtc.RTPCodecParameters{RTPCodecCapability: pcma, PayloadType: 8})
	}
	m := &webrtc.MediaEngine{}
	for _, c := range video {
		c.RTCPFeedback = []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "goog-remb"}}
		if err := m.RegisterCodec(c, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, err
		}
	}
	for _, c := range audio {
		if err := m.RegisterCodec(c, webrtc.RTPCodecTypeAudio); err != nil {
			return nil, err
		}
	}
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, ir); err != nil {
		return nil, err
	}
	return webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(ir), webrtc.WithSettingEngine(se)), nil
}

var (
	h264 = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: h264Fmtp}
	h265 = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH265, ClockRate: 90000, SDPFmtpLine: "level-id=180;profile-id=1;tier-flag=0;tx-mode=SRST"}
	opus = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"}
	pcmu = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000}
	pcma = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMA, ClockRate: 8000}

	capabilities = map[media.Codec]webrtc.RTPCodecCapability{
		media.H264: h264, media.H265: h265, media.Opus: opus, media.PCMU: pcmu, media.PCMA: pcma,
	}
)

func (e *Engine) Close() {
	e.endWhere(func(*peer) bool { return true })
	e.mux.Close()
}

// EndSession cuts everything a login session is watching.
func (e *Engine) EndSession(session string) {
	e.endWhere(func(p *peer) bool { return !p.phone && p.Session == session })
}

// EndCamera cuts all viewers of a camera.
func (e *Engine) EndCamera(camera string) {
	e.endWhere(func(p *peer) bool { return !p.phone && p.Camera == camera })
}

// EndPhone cuts the connection of a camera phone.
func (e *Engine) EndPhone(camera string) {
	e.endWhere(func(p *peer) bool { return p.phone && p.Camera == camera })
}

// EndViewer ends one viewer of the session and reports whether there was one.
func (e *Engine) EndViewer(session, id string) bool {
	return e.endWhere(func(p *peer) bool { return !p.phone && p.Session == session && p.id == id }) > 0
}

// Viewers counts the viewers of a camera, or all of them for "".
func (e *Engine) Viewers(camera string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, p := range e.peers {
		if !p.phone && (camera == "" || p.Camera == camera) {
			n++
		}
	}
	return n
}

// Sessions lists the login sessions that are watching something.
func (e *Engine) Sessions() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[string]bool{}
	for _, p := range e.peers {
		if !p.phone {
			seen[p.Session] = true
		}
	}
	return slices.Collect(maps.Keys(seen))
}

func (e *Engine) endWhere(match func(*peer) bool) int {
	e.mu.Lock()
	var out []*peer
	for id, p := range e.peers {
		if match(p) {
			out = append(out, p)
			delete(e.peers, id)
		}
	}
	e.mu.Unlock()
	for _, p := range out {
		p.end()
		if err := p.pc.Close(); err != nil {
			slog.Warn("closing a video connection", "reason", err)
		}
	}
	return len(out)
}

func (e *Engine) add(api *webrtc.API, p *peer) error {
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return err
	}
	p.id, p.pc = rand.Text(), pc
	e.mu.Lock()
	full := len(e.peers) >= maxPeers
	if !full {
		e.peers[p.id] = p
	}
	e.mu.Unlock()
	if full {
		return errors.Join(ErrBusy, pc.Close())
	}
	self := func(q *peer) bool { return q == p }
	timer := time.AfterFunc(connectTimeout, func() { e.endWhere(self) })
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		switch s {
		case webrtc.PeerConnectionStateConnected:
			timer.Stop()
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			timer.Stop()
			go e.endWhere(self) // Close waits for this callback
		}
	})
	return nil
}

func (e *Engine) remove(p *peer) { e.endWhere(func(q *peer) bool { return q == p }) }

// answer finishes the exchange. All addresses are in the answer: there is no
// second step.
func answer(pc *webrtc.PeerConnection) (string, error) {
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrBadOffer, err)
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(a); err != nil {
		return "", fmt.Errorf("%w: %w", ErrBadOffer, err)
	}
	<-done
	return pc.LocalDescription().SDP, nil
}

func setOffer(pc *webrtc.PeerConnection, sdp string) error {
	if !strings.Contains(sdp, "m=video") {
		return ErrBadOffer
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		return fmt.Errorf("%w: %w", ErrBadOffer, err)
	}
	return nil
}
