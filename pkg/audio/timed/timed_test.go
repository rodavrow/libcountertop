package timed

import (
	"testing"
	"time"
)

type fakeSink struct {
	attached Renderer
	heard    uint64
}

func (s *fakeSink) Attach(r Renderer)        { s.attached = r }
func (s *fakeSink) FrameAt(time.Time) uint64 { return s.heard }

func TestTheFrameHeardNowComesFromTheSink(t *testing.T) {
	sink := &fakeSink{heard: 5000}
	o := NewOutput("test", sink)
	if got := o.heard(9000); got != 5000 {
		t.Fatalf("heard frame %d, want the sink's 5000", got)
	}
	sink.heard = 7200
	if got := o.heard(9000); got != 7200 {
		t.Errorf("a later sink frame was not followed: %d", got)
	}
}

func TestBackendControlsRemainLiveAndVolumeIsClamped(t *testing.T) {
	volume := 35
	muted := false
	o := NewOutput(
		"test",
		&fakeSink{},
		Controls{
			Volume: controlVolume{&volume},
			Media:  controlMedia{&muted},
		},
	)
	o.SetVolume(500)
	if volume != 100 || o.Volume() != 100 {
		t.Fatal(volume, o.Volume())
	}
	o.SetMuted(true)
	if !muted {
		t.Fatal("mute did not reach the backend")
	}
}

type controlVolume struct{ level *int }

func (v controlVolume) Level() int           { return *v.level }
func (v controlVolume) Set(level int)        { *v.level = level }
func (controlVolume) Watch(func(int)) func() { return func() {} }

type controlMedia struct{ muted *bool }

func (m controlMedia) Mute(on bool) { *m.muted = on }

func TestNegotiatedOutputAttachesAndDetachesTheDeviceRenderer(t *testing.T) {
	sink := &fakeSink{}
	o := NewOutput("test", sink)
	if err := o.Open(Rate, Channels, Bits); err != nil {
		t.Fatal(err)
	}
	if sink.attached != o {
		t.Fatal("renderer not attached")
	}
	o.Close()
	if sink.attached != nil {
		t.Fatal("renderer remains attached")
	}
}

type stepClock struct {
	now    int64
	synced bool
}

func (c *stepClock) Local(server int64) time.Time {
	return time.Unix(0, 0).Add(time.Duration(server) * time.Microsecond)
}
func (c *stepClock) Now() int64   { return c.now }
func (c *stepClock) Synced() bool { return c.synced }

func TestAnUnsyncedClockLeavesTheAudioUncorrected(t *testing.T) {
	o := anchored(t)
	o.Use(&stepClock{now: microsFor(-4 * driftBand), synced: false})
	o.Write(microsFor(0), tone(480, 1))
	o.Render(1000, frames(48))
	if drift, corrected := o.Drifting(); drift != 0 || corrected != 0 {
		t.Errorf("corrected without a synced clock: drift %v corrected %d", drift, corrected)
	}
}
