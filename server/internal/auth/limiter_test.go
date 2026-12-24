package auth

import (
	"testing"
	"time"
)

func TestLimiterBlocksAfterMaxFailuresFor15Minutes(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(5, func() time.Time { return now })
	for i := range 5 {
		if !l.Allowed("owner|192.168.0.7") {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("owner|192.168.0.7")
	}
	if l.Allowed("owner|192.168.0.7") {
		t.Fatal("still allowed after 5 failures")
	}
	if !l.Allowed("owner|192.168.0.8") {
		t.Fatal("another key was blocked too")
	}
	now = now.Add(15*time.Minute - time.Second)
	if l.Allowed("owner|192.168.0.7") {
		t.Fatal("allowed again before 15 minutes")
	}
	now = now.Add(time.Second)
	if !l.Allowed("owner|192.168.0.7") {
		t.Fatal("still blocked after 15 minutes")
	}
}

func TestLimiterForgetsOnSuccessAndAfterTheWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(2, func() time.Time { return now })
	l.Fail("k")
	l.Reset("k")
	l.Fail("k")
	if !l.Allowed("k") {
		t.Fatal("a success did not clear earlier failures")
	}
	now = now.Add(15 * time.Minute)
	l.Fail("k")
	if !l.Allowed("k") {
		t.Fatal("a failure older than the window was counted")
	}
}
