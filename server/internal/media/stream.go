// Package media moves video from cameras to viewers without re-encoding.
package media

import (
	"slices"
	"sync"
	"time"
)

type Codec string

const (
	H264 Codec = "H264"
	H265 Codec = "H265"
	PCMU Codec = "PCMU"
	PCMA Codec = "PCMA"
	Opus Codec = "opus"
)

// Format says what a camera sends. Audio is empty when there is none.
type Format struct{ Video, Audio Codec }

// Frame is one picture (NALUs) or one piece of sound (Audio).
type Frame struct {
	NALUs  [][]byte
	Audio  []byte
	PTS    int64 // in the clock of the codec, 90 kHz for video
	Key    bool
	Cached bool // sent before the viewer joined: show it at once
}

const (
	maxCachedFrames = 300 // 20 seconds at 15 pictures a second
	maxCachedBytes  = 8 << 20
	viewerQueue     = maxCachedFrames + 128
)

// Stream is one camera. The camera writes, any number of viewers read.
type Stream struct {
	now func() time.Time

	mu       sync.Mutex
	format   Format
	params   map[byte][]byte // newest parameter sets by NAL type
	gop      []*Frame        // from the last key frame on, so a new viewer sees a picture at once
	gopBytes int
	last     time.Time
	subs     map[*Subscription]struct{}
}

func NewStream(now func() time.Time) *Stream {
	return &Stream{now: now, subs: map[*Subscription]struct{}{}}
}

// Start begins a new run of the camera, at the first connection and after each
// reconnection.
func (s *Stream) Start(f Format) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.format = f
	s.params = map[byte][]byte{}
	s.dropCache()
	for sub := range s.subs {
		sub.waitKey = true
		if f != (Format{}) && sub.format != (Format{}) && f != sub.format {
			close(sub.gone)
			delete(s.subs, sub)
		}
	}
}

// Stop forgets the last pictures, so a camera that is off shows nothing.
func (s *Stream) Stop() {
	s.Start(Format{})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = time.Time{}
}

func (s *Stream) Format() Format {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.format
}

// LastFrame is when the last picture came, or zero.
func (s *Stream) LastFrame() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// SetParams gives parameter sets that came outside the video, as in the RTSP
// description.
func (s *Stream) SetParams(nalus [][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keepParams(nalus)
}

func (s *Stream) WriteVideo(nalus [][]byte, pts int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = s.now()
	s.keepParams(nalus)
	f := &Frame{NALUs: nalus, PTS: pts}
	if isKey(s.format.Video, nalus) {
		f.Key = true
		f.NALUs = s.withParams(nalus)
		s.dropCache()
	}
	if f.Key || len(s.gop) > 0 {
		s.gop = append(s.gop, f)
		for _, n := range f.NALUs {
			s.gopBytes += len(n)
		}
		if len(s.gop) > maxCachedFrames || s.gopBytes > maxCachedBytes {
			s.dropCache()
		}
	}
	for sub := range s.subs {
		sub.push(f)
	}
}

func (s *Stream) WriteAudio(data []byte, pts int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := &Frame{Audio: data, PTS: pts}
	for sub := range s.subs {
		sub.push(f)
	}
}

func (s *Stream) dropCache() { s.gop, s.gopBytes = nil, 0 }

func (s *Stream) keepParams(nalus [][]byte) {
	for _, n := range nalus {
		if t, ok := nalType(s.format.Video, n); ok && isParam(s.format.Video, t) {
			s.params[t] = n
		}
	}
}

// withParams puts the newest parameter sets before a key frame that lacks them.
func (s *Stream) withParams(nalus [][]byte) [][]byte {
	present := map[byte]bool{}
	for _, n := range nalus {
		if t, ok := nalType(s.format.Video, n); ok {
			present[t] = true
		}
	}
	var out [][]byte
	for _, t := range paramTypes(s.format.Video) {
		if p := s.params[t]; p != nil && !present[t] {
			out = append(out, p)
		}
	}
	return append(out, nalus...)
}

// Subscription is one viewer of a stream.
type Subscription struct {
	stream  *Stream
	format  Format
	frames  chan *Frame
	gone    chan struct{}
	waitKey bool // guarded by stream.mu
}

func (s *Stream) Subscribe() *Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub := &Subscription{stream: s, format: s.format, frames: make(chan *Frame, viewerQueue), gone: make(chan struct{}), waitKey: true}
	for _, f := range s.gop {
		cached := *f
		cached.Cached = true
		sub.push(&cached)
	}
	s.subs[sub] = struct{}{}
	return sub
}

func (s *Subscription) Frames() <-chan *Frame { return s.frames }

// Gone is closed when the camera came back with another codec. The viewer has
// to connect again.
func (s *Subscription) Gone() <-chan struct{} { return s.gone }

func (s *Subscription) Close() {
	s.stream.mu.Lock()
	defer s.stream.mu.Unlock()
	delete(s.stream.subs, s)
}

// push never waits. A viewer that is too slow loses pictures up to the next
// key frame instead of holding up the camera and the other viewers.
func (s *Subscription) push(f *Frame) {
	if f.Audio == nil {
		if s.waitKey && !f.Key {
			return
		}
		s.waitKey = false
	}
	select {
	case s.frames <- f:
	default:
		s.waitKey = true
	}
}

func nalType(codec Codec, n []byte) (byte, bool) {
	if len(n) == 0 {
		return 0, false
	}
	if codec == H265 {
		return n[0] >> 1 & 0x3f, true
	}
	return n[0] & 0x1f, true
}

func paramTypes(codec Codec) []byte {
	if codec == H265 {
		return []byte{32, 33, 34} // VPS, SPS, PPS
	}
	return []byte{7, 8} // SPS, PPS
}

func isParam(codec Codec, t byte) bool { return slices.Contains(paramTypes(codec), t) }

func isKey(codec Codec, nalus [][]byte) bool {
	for _, n := range nalus {
		t, ok := nalType(codec, n)
		if ok && (codec == H264 && t == 5 || codec == H265 && t >= 16 && t <= 21) {
			return true
		}
	}
	return false
}
