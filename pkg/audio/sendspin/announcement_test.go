package sendspin

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/audio/sound"
	tones "github.com/ygelfand/libcountertop/pkg/audio/tone"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type announcementSpeaker struct {
	mu     sync.Mutex
	ducked bool
}

func (*announcementSpeaker) Drain()                                      {}
func (*announcementSpeaker) Queued() int                                 { return 0 }
func (*announcementSpeaker) Latency() time.Duration                      { return 0 }
func (*announcementSpeaker) Chime(schema.Stream, float64, ...tones.Note) {}
func (*announcementSpeaker) Overlay(schema.Stream, []int16)              {}
func (*announcementSpeaker) SetActive(bool)                              {}

func (s *announcementSpeaker) DuckMedia(on bool) {
	s.mu.Lock()
	s.ducked = on
	s.mu.Unlock()
}

func (s *announcementSpeaker) isDucked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ducked
}

func finishAnnouncement(t *testing.T, c *sound.Claim) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("announcement did not finish")
	}
}

func TestAnAnnouncementDucksTheSpeakerAndKeepsTheTimeline(t *testing.T) {
	o := anchored(t)
	serverNow := microsFor(-tailFrames)
	o.now = func() int64 { return serverNow }
	for i := range 3 {
		o.write(microsFor(int64(i*48)), tone(48, int16(1000*(i+1))))
	}
	speaker := &announcementSpeaker{}
	d := sound.NewDriver(speaker)
	d.Backgrounds().Took(o)
	end := make(chan struct{})
	c := d.Announce(func(ctx context.Context, _ *announcementSpeaker) error {
		select {
		case <-end:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	t.Cleanup(func() { d.Silence() })

	if !speaker.isDucked() {
		t.Error("the announcement did not duck the speaker's media")
	}
	if got := rendered(o, 1000, 48)[0]; got != 1000 {
		t.Errorf("sendspin scaled its own music to %d, want 1000", got)
	}
	close(end)
	finishAnnouncement(t, c)
	if speaker.isDucked() {
		t.Error("the speaker's media stayed ducked after the announcement")
	}
	serverNow = microsFor(96 - tailFrames)
	if got := rendered(o, 1096, 48)[0]; got != 3000 {
		t.Fatalf("after the announcement = %d, want the current frame 3000", got)
	}
	if o.frame != 1000 || o.at != 0 || o.corrected != 0 {
		t.Fatalf(
			"the announcement moved the timeline: frame=%d at=%d corrected=%d",
			o.frame,
			o.at,
			o.corrected,
		)
	}
}

func TestAnnouncementFailureAndCancellationPreserveLiveVolume(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		o := anchored(t)
		level := 67
		o.controls = Controls{Volume: controlVolume{&level}}
		o.write(microsFor(0), tone(48, 1000))
		o.write(microsFor(48), tone(48, 2000))
		speaker := &announcementSpeaker{}
		d := sound.NewDriver(speaker)
		d.Backgrounds().Took(o)
		end := make(chan struct{})
		failure := errors.New("fetch failed")
		c := d.Announce(func(ctx context.Context, _ *announcementSpeaker) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-end:
				return failure
			}
		})
		if !speaker.isDucked() {
			t.Fatal("music did not duck")
		}
		o.setVolume(43)
		if cancel {
			d.Silence()
		} else {
			close(end)
		}
		finishAnnouncement(t, c)
		if !cancel && !errors.Is(c.Err(), failure) {
			t.Fatalf("lost failure: %v", c.Err())
		}
		if o.volume() != 43 || speaker.isDucked() {
			t.Fatalf("volume %d, still ducked %v", o.volume(), speaker.isDucked())
		}
		if got := rendered(o, 1048, 48)[0]; got != 2000 {
			t.Fatalf("music lost its current frame: %d", got)
		}
	}
}

func TestMixingWithAnAttachedSourceClampsPeaksWithoutWrapping(t *testing.T) {
	for _, peak := range []int16{32767, -32768} {
		o := anchored(t)
		o.write(microsFor(0), tone(48, peak))
		bus := &mix.Bus{}
		bus.Attach(o)
		bus.Push(schema.StreamVoice, tone(48, peak))
		mixed := make([]int32, 48*Channels)
		bus.Next(1000, mixed)
		for _, sample := range mixed {
			if sample <= 32767 && sample >= -32768 {
				t.Fatalf("test did not exercise saturation: %d", sample)
			}
			if got := mix.Clamp(sample); got != peak {
				t.Fatalf("mixed peak wrapped: %d -> %d, want %d", sample, got, peak)
			}
		}
	}
}
