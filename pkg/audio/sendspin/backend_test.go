package sendspin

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
	o := NewOutput(sink)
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
		&fakeSink{},
		Controls{
			Volume: controlVolume{&volume},
			Media:  controlMedia{&muted},
		},
	)
	o.setVolume(500)
	if volume != 100 || o.volume() != 100 {
		t.Fatal(volume, o.volume())
	}
	o.setMuted(true)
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
	o := NewOutput(sink)
	if err := o.open(Rate, Channels, Bits); err != nil {
		t.Fatal(err)
	}
	if sink.attached != o {
		t.Fatal("renderer not attached")
	}
	o.close()
	if sink.attached != nil {
		t.Fatal("renderer remains attached")
	}
}
func TestOnlyOneServerCanHoldTheRoom(t *testing.T) {
	l := NewListener(nil, nil, func() Identity { return Identity{} }, Callbacks{})
	if !l.take() || l.take() {
		t.Fatal("concurrent server admitted")
	}
	l.give()
	if !l.take() {
		t.Fatal("room not released")
	}
}
