package media

import (
	"testing"
	"time"
)

var (
	sps   = []byte{0x67, 1}
	pps   = []byte{0x68, 2}
	idr   = []byte{0x65, 3}
	delta = []byte{0x41, 4}
)

func next(t *testing.T, s *Subscription) *Frame {
	t.Helper()
	select {
	case f := <-s.Frames():
		return f
	case <-time.After(time.Second):
		t.Fatal("no frame")
		return nil
	}
}

func empty(t *testing.T, s *Subscription) {
	t.Helper()
	select {
	case f := <-s.Frames():
		t.Fatalf("unexpected frame %+v", f)
	default:
	}
}

func TestANewViewerStartsAtTheLastKeyFrame(t *testing.T) {
	s := NewStream(time.Now)
	s.Start(Format{Video: H264})
	s.WriteVideo([][]byte{sps, pps, idr}, 0)
	s.WriteVideo([][]byte{delta}, 3000)
	s.WriteVideo([][]byte{sps, pps, idr}, 6000)
	s.WriteVideo([][]byte{delta}, 9000)
	sub := s.Subscribe()
	defer sub.Close()
	if f := next(t, sub); !f.Key || f.PTS != 6000 || !f.Cached {
		t.Fatalf("first frame is not the last key frame: %+v", f)
	}
	if f := next(t, sub); f.PTS != 9000 || !f.Cached {
		t.Fatalf("got %+v", f)
	}
	empty(t, sub)
	s.WriteVideo([][]byte{delta}, 12000)
	if f := next(t, sub); f.PTS != 12000 || f.Cached {
		t.Fatalf("got %+v", f)
	}
}

func TestKeyFramesAlwaysCarryTheParameterSets(t *testing.T) {
	// Many cameras send SPS and PPS only once, or only in the RTSP answer.
	s := NewStream(time.Now)
	s.Start(Format{Video: H264})
	s.SetParams([][]byte{sps, pps})
	sub := s.Subscribe()
	defer sub.Close()
	s.WriteVideo([][]byte{idr}, 0)
	if f := next(t, sub); len(f.NALUs) != 3 || f.NALUs[0][0] != 0x67 || f.NALUs[1][0] != 0x68 {
		t.Fatalf("got %v", f.NALUs)
	}
	newSPS := []byte{0x67, 9}
	s.WriteVideo([][]byte{newSPS, pps, idr}, 1)
	if f := next(t, sub); len(f.NALUs) != 3 || f.NALUs[0][1] != 9 {
		t.Fatalf("got %v", f.NALUs)
	}
	s.WriteVideo([][]byte{idr}, 2)
	if f := next(t, sub); f.NALUs[0][1] != 9 {
		t.Fatalf("the newest parameter set was not used: %v", f.NALUs)
	}
}

func TestH265KeyFrames(t *testing.T) {
	vps, hsps, hpps, hidr := []byte{32 << 1, 1}, []byte{33 << 1, 1}, []byte{34 << 1, 1}, []byte{19 << 1, 1}
	s := NewStream(time.Now)
	s.Start(Format{Video: H265})
	s.SetParams([][]byte{vps, hsps, hpps})
	sub := s.Subscribe()
	defer sub.Close()
	s.WriteVideo([][]byte{{1 << 1, 1}}, 0) // not a key frame: nothing to show yet
	empty(t, sub)
	s.WriteVideo([][]byte{hidr}, 1)
	if f := next(t, sub); !f.Key || len(f.NALUs) != 4 {
		t.Fatalf("got %+v", f)
	}
}

func TestASlowViewerSkipsToAKeyFrameAndNeverStopsTheCamera(t *testing.T) {
	s := NewStream(time.Now)
	s.Start(Format{Video: H264})
	slow := s.Subscribe()
	defer slow.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.WriteVideo([][]byte{sps, pps, idr}, 0)
		for i := range 2000 {
			s.WriteVideo([][]byte{delta}, int64(i+1))
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a viewer that does not read stopped the camera")
	}
	last := int64(-1)
	for len(slow.Frames()) > 0 {
		f := next(t, slow)
		if f.PTS != last+1 {
			t.Fatalf("a frame is missing inside a run: %d after %d", f.PTS, last)
		}
		last = f.PTS
	}
	s.WriteVideo([][]byte{delta}, 5000)
	empty(t, slow) // would show garbage
	s.WriteVideo([][]byte{sps, pps, idr}, 5001)
	if f := next(t, slow); !f.Key {
		t.Fatal("did not resume at a key frame")
	}
}

func TestACameraWithoutKeyFramesDoesNotFillTheMemory(t *testing.T) {
	s := NewStream(time.Now)
	s.Start(Format{Video: H264})
	s.WriteVideo([][]byte{sps, pps, idr}, 0)
	for i := range 5000 {
		s.WriteVideo([][]byte{delta}, int64(i))
	}
	if len(s.gop) > maxCachedFrames {
		t.Fatalf("%d frames cached", len(s.gop))
	}
	sub := s.Subscribe()
	defer sub.Close()
	empty(t, sub) // a run that lost its key frame is useless
}

func TestLastFrameTimeAndSound(t *testing.T) {
	now := time.Unix(100, 0)
	s := NewStream(func() time.Time { return now })
	s.Start(Format{Video: H264, Audio: PCMA})
	if !s.LastFrame().IsZero() {
		t.Fatal("a frame time without a frame")
	}
	s.WriteVideo([][]byte{sps, pps, idr}, 0)
	if !s.LastFrame().Equal(now) {
		t.Fatal("frame time not kept")
	}
	s.WriteAudio([]byte{1}, 0)
	sub := s.Subscribe()
	defer sub.Close()
	if f := next(t, sub); f.Audio != nil {
		t.Fatal("old sound was sent to a new viewer")
	}
	s.WriteAudio([]byte{2}, 160)
	if f := next(t, sub); len(f.Audio) != 1 || f.PTS != 160 {
		t.Fatalf("got %+v", f)
	}
	now = now.Add(time.Minute)
	s.WriteAudio([]byte{3}, 320)
	if s.LastFrame().Equal(now) {
		t.Fatal("sound alone counts as a picture")
	}
}

func TestStopHidesOldPicturesAndAnotherCodecEndsTheViewer(t *testing.T) {
	s := NewStream(time.Now)
	s.Start(Format{Video: H264})
	s.WriteVideo([][]byte{sps, pps, idr}, 0)
	sub := s.Subscribe()
	defer sub.Close()
	next(t, sub)
	s.Stop()
	late := s.Subscribe()
	defer late.Close()
	empty(t, late) // the last picture of a camera that is off
	if !s.LastFrame().IsZero() || s.Format() != (Format{}) {
		t.Fatal("still looks alive")
	}
	s.Start(Format{Video: H264}) // the same camera is back
	s.WriteVideo([][]byte{sps, pps, idr}, 7)
	if f := next(t, sub); f.PTS != 7 {
		t.Fatalf("got %+v", f)
	}
	select {
	case <-sub.Gone():
		t.Fatal("the viewer was ended")
	default:
	}
	s.Start(Format{Video: H265})
	select {
	case <-sub.Gone():
	default:
		t.Fatal("a viewer negotiated for H.264 stayed on an H.265 stream")
	}
}
