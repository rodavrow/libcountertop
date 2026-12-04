package rtc

import (
	"testing"
	"time"
)

func TestStampsKeepRisingAcrossTheTimestampWrap(t *testing.T) {
	var s stamps
	start := uint32(1<<32 - 2*videoClock)

	var got []time.Duration
	for n := range uint32(5) {
		got = append(got, s.at(start+n*videoClock))
	}

	for n, pts := range got {
		if want := time.Duration(n) * time.Second; pts != want {
			t.Errorf("frame %d: PTS = %v, want %v", n, pts, want)
		}
	}
}

func TestStampsCountPastTwoDaysOfSession(t *testing.T) {
	var s stamps
	const step = 3600 * videoClock
	ts := uint32(12345)
	s.at(ts)

	var pts time.Duration
	for range 50 {
		ts += step
		pts = s.at(ts)
	}

	if want := 50 * time.Hour; pts != want {
		t.Errorf("PTS after 50 hourly steps = %v, want %v", pts, want)
	}
}

func TestStampsPlaceALateFrameJustBeforeItsNeighbour(t *testing.T) {
	var s stamps
	s.at(1000)
	s.at(1000 + videoClock)

	pts := s.at(1000 + videoClock/2)

	if want := 500 * time.Millisecond; pts != want {
		t.Errorf("late frame PTS = %v, want %v", pts, want)
	}
}

func TestStampsKeepSubSecondPrecision(t *testing.T) {
	var s stamps
	s.at(0)

	pts := s.at(3600)

	if want := 40 * time.Millisecond; pts != want {
		t.Errorf("PTS = %v, want %v", pts, want)
	}
}
