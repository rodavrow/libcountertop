package sound

import (
	"context"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/background"
	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type Player interface {
	Drain()
	Queued() int
	Latency() time.Duration
	DuckMedia(on bool)
	SetActive(on bool)
	Chime(s schema.Stream, level float64, notes ...tone.Note)
	Overlay(s schema.Stream, samples []int16)
}

type Background interface {
	Hold(h background.Hold)
}

type Driver[P Player] struct {
	p P

	mu  sync.Mutex
	now *Claim
	bg  Background
	arb *background.Arbiter

	settling sync.Mutex
	held     background.Hold
}

func NewDriver[P Player](p P) *Driver[P] { return &Driver[P]{p: p} }

const dry = 400 * time.Millisecond

func (d *Driver[P]) Yields(b Background) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bg = b
}

func (d *Driver[P]) Backgrounds() *background.Arbiter {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.arb == nil {
		d.arb = &background.Arbiter{Ducked: d.p.DuckMedia, Sounding: d.p.SetActive}
		d.bg = d.arb
	}
	return d.arb
}

func (d *Driver[P]) Claim(name string, play func(ctx context.Context, p P) error) *Claim {
	return d.claim(name, background.Exclusive, play)
}

func (d *Driver[P]) Announce(play func(ctx context.Context, p P) error) *Claim {
	return d.claim("announce", background.Shared, play)
}

func (d *Driver[P]) claim(
	name string,
	hold background.Hold,
	play func(ctx context.Context, p P) error,
) *Claim {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Claim{name: name, hold: hold, cancel: cancel, done: make(chan struct{})}

	d.mu.Lock()
	previous := d.now
	d.now = c
	d.mu.Unlock()

	d.settle()
	previous.preempt(d.p)

	go func() {
		defer close(c.done)
		defer d.release(c)

		if err := play(ctx, d.p); err != nil {
			c.fail(err)
		}
		c.mark(d.await(ctx))
	}()
	return c
}

func (d *Driver[P]) Interject(play func(p P)) { play(d.p) }

func (d *Driver[P]) Chime(s schema.Stream, notes []tone.Note) {
	if d == nil || len(notes) == 0 {
		return
	}
	d.Interject(func(p P) { p.Chime(s, tone.Level, notes...) })
}

func (d *Driver[P]) Sound(s schema.Stream, level float64, snd tone.Sound) {
	if d == nil || snd.Empty() {
		return
	}
	d.Interject(func(p P) {
		if len(snd.Clip) > 0 {
			p.Overlay(s, mix.Scale(snd.Clip, level))
			return
		}
		p.Chime(s, level, snd.Notes...)
	})
}

func (d *Driver[P]) Silence() {
	d.mu.Lock()
	c := d.now
	d.now = nil
	d.mu.Unlock()

	c.stop(d.p)
	d.p.Drain()
	d.settle()
}

func (d *Driver[P]) Busy() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.now != nil && !d.now.Finished()
}

func (d *Driver[P]) release(c *Claim) {
	d.mu.Lock()
	if d.now != c {
		d.mu.Unlock()
		return
	}
	d.now = nil
	d.mu.Unlock()

	d.settle()
}

func (d *Driver[P]) settle() {
	d.settling.Lock()
	defer d.settling.Unlock()

	d.mu.Lock()
	want := background.Free
	if d.now != nil {
		want = d.now.hold
	}
	bg := d.bg
	d.mu.Unlock()

	if bg == nil || want == d.held {
		return
	}
	d.held = want
	bg.Hold(want)
}

func (d *Driver[P]) await(ctx context.Context) time.Time {
	const tick = 50 * time.Millisecond

	var empty time.Time
	for {
		select {
		case <-ctx.Done():
			return time.Now()
		case <-time.After(tick):
		}

		if d.p.Queued() > 0 {
			empty = time.Time{}
			continue
		}
		if empty.IsZero() {
			empty = time.Now()
		}
		if time.Since(empty) >= dry {
			time.Sleep(d.p.Latency())
			return empty
		}
	}
}
