package sendspin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/audio/sound"
	tones "github.com/ygelfand/libcountertop/pkg/audio/tone"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type announcementSpeaker struct{}

func (*announcementSpeaker) Drain()                                      {}
func (*announcementSpeaker) Queued() int                                 { return 0 }
func (*announcementSpeaker) Chime(schema.Stream, float64, ...tones.Note) {}
func (*announcementSpeaker) Overlay(schema.Stream, []int16)              {}

func finishAnnouncement(t *testing.T, c *sound.Claim) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("announcement did not finish")
	}
}

func TestAnnouncementRendersMusicAtConfiguredGainAndKeepsTimeline(t *testing.T) {
	for _, depth := range []float64{-40, -15, -6, -3} {
		t.Run(fmt.Sprintf("%gdB", depth), func(t *testing.T) {
			o := anchored(t)
			o.controls.Settings = controlSettings{&depth}
			serverNow := microsFor(-tailFrames)
			o.now = func() int64 { return serverNow }
			for i := range 3 {
				o.write(microsFor(int64(i*48)), tone(48, int16(1000*(i+1))))
			}
			d := sound.NewDriver(&announcementSpeaker{})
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
			music := rendered(o, 1000, 48)
			want := int16(1000 * math.Pow(10, depth/20))
			for _, sample := range music {
				if math.Abs(float64(sample)-float64(want)) > 1 {
					t.Errorf("music during announcement = %d, want %d", sample, want)
					break
				}
			}
			bus := &mix.Bus{}
			bus.Attach(o)
			bus.Push(schema.StreamVoice, tone(48, 3000))
			mixed := make([]int32, 48*Channels)
			serverNow = microsFor(48 - tailFrames)
			bus.Next(1048, mixed)
			wantMix := int32(3000 + int16(2000*math.Pow(10, depth/20)))
			for _, sample := range mixed {
				if math.Abs(float64(sample)-float64(wantMix)) > 1 {
					t.Errorf("mixed sample = %d, want %d", sample, wantMix)
					break
				}
			}
			close(end)
			finishAnnouncement(t, c)
			serverNow = microsFor(96 - tailFrames)
			for _, sample := range rendered(o, 1096, 48) {
				if sample != 3000 {
					t.Fatalf(
						"after announcement = %d, want current frame at original gain 3000",
						sample,
					)
				}
			}
			if o.frame != 1000 || o.at != 0 || o.corrected != 0 {
				t.Fatalf(
					"announcement moved the Sendspin timeline: frame=%d at=%d corrected=%d",
					o.frame,
					o.at,
					o.corrected,
				)
			}
		})
	}
}

func TestAnnouncementFailureAndCancellationPreserveLiveVolume(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		o := anchored(t)
		depth := -6.0
		level := 67
		o.controls = Controls{Settings: controlSettings{&depth}, Volume: controlVolume{&level}}
		o.write(microsFor(0), tone(48, 1000))
		o.write(microsFor(48), tone(48, 2000))
		d := sound.NewDriver(&announcementSpeaker{})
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
		if got := rendered(o, 1000, 48)[0]; got < 500 || got > 502 {
			t.Fatalf("music did not duck: %d", got)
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
		if o.volume() != 43 || o.gain != 1 {
			t.Fatalf("restored stale volume or gain: %d/%f", o.volume(), o.gain)
		}
		if got := rendered(o, 1048, 48)[0]; got != 2000 {
			t.Fatalf("music lost its current frame: %d", got)
		}
	}
}

func TestAnnouncementMixClampsPeaksWithoutWrapping(t *testing.T) {
	for _, peak := range []int16{32767, -32768} {
		o := anchored(t)
		depth := -3.0
		o.controls.Settings = controlSettings{&depth}
		o.write(microsFor(0), tone(48, peak))
		d := sound.NewDriver(&announcementSpeaker{})
		d.Backgrounds().Took(o)
		c := d.Announce(
			func(ctx context.Context, _ *announcementSpeaker) error { <-ctx.Done(); return ctx.Err() },
		)
		bus := &mix.Bus{}
		bus.Attach(o)
		bus.Push(schema.StreamVoice, tone(48, peak))
		mixed := make([]int32, 48*Channels)
		bus.Next(1000, mixed)
		d.Silence()
		finishAnnouncement(t, c)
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
