package sound

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type announcementBackground struct {
	mu         sync.Mutex
	down, duck bool
	mix        bool
}

func (p *announcementBackground) Stand(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = on
}

func (p *announcementBackground) Duck(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.duck = on
}

func (*announcementBackground) Requeue() {}

func (p *announcementBackground) MixAnnouncements() bool { return p.mix }

func (p *announcementBackground) check(t *testing.T, down, duck bool) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down != down || p.duck != duck {
		t.Fatalf("background down=%v duck=%v, want %v/%v", p.down, p.duck, down, duck)
	}
}

func announcementDriver(mix bool) (*Driver[*fake], *announcementBackground) {
	d := driver()
	p := &announcementBackground{mix: mix}
	d.Backgrounds().Took(p)
	return d, p
}

func untilCancelled(ctx context.Context, _ *fake) error { <-ctx.Done(); return ctx.Err() }

func TestAnnouncementCompletionFailureAndCancellationRestoreBackground(t *testing.T) {
	for _, outcome := range []string{"complete", "error", "cancel"} {
		t.Run(outcome, func(t *testing.T) {
			d, p := announcementDriver(true)
			end := make(chan struct{})
			failure := errors.New("failed to fetch announcement")
			c := d.Announce(func(ctx context.Context, _ *fake) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-end:
				}
				if outcome == "error" {
					return failure
				}
				return nil
			})
			p.check(t, false, true)
			if outcome == "cancel" {
				d.Silence()
			} else {
				close(end)
			}
			waitFor(t, c)
			p.check(t, false, false)
			if outcome == "error" && !errors.Is(c.Err(), failure) {
				t.Fatalf("error lost: %v", c.Err())
			}
			if outcome == "cancel" && !c.Stopped() {
				t.Fatal("cancelled announcement not marked stopped")
			}
		})
	}
}

func TestSuccessiveAnnouncementsKeepMusicDuckedUntilTheLastEnds(t *testing.T) {
	d, p := announcementDriver(true)
	first := d.Announce(untilCancelled)
	second := d.Announce(untilCancelled)
	waitFor(t, first)
	if !first.Stopped() {
		t.Fatal("first announcement was not preempted")
	}
	p.check(t, false, true)
	d.Silence()
	waitFor(t, second)
	p.check(t, false, false)
}

func TestConcurrentAnnouncementsAndSilenceLeaveNoBackgroundHold(t *testing.T) {
	d, p := announcementDriver(true)
	var wg sync.WaitGroup
	claims := make(chan *Claim, 24)
	for i := range 24 {
		wg.Go(func() {
			if i%4 == 0 {
				d.Silence()
			} else {
				claims <- d.Announce(untilCancelled)
			}
		})
	}
	wg.Wait()
	last := d.Announce(untilCancelled)
	p.check(t, false, true)
	d.Silence()
	waitFor(t, last)
	close(claims)
	for c := range claims {
		waitFor(t, c)
	}
	p.check(t, false, false)
}

func TestExclusiveClaimsStillSilenceSendspinAndPreemptAnnouncements(t *testing.T) {
	for _, name := range []string{"reply", "call", "broadcast"} {
		t.Run(name, func(t *testing.T) {
			d, p := announcementDriver(true)
			first := d.Announce(untilCancelled)
			exclusive := d.Claim(name, untilCancelled)
			waitFor(t, first)
			p.check(t, true, false)
			next := d.Announce(untilCancelled)
			waitFor(t, exclusive)
			p.check(t, false, true)
			d.Silence()
			waitFor(t, next)
			p.check(t, false, false)
		})
	}
}

func TestQueuedBackgroundStillYieldsToAnnouncements(t *testing.T) {
	d, p := announcementDriver(false)
	c := d.Announce(untilCancelled)
	p.check(t, true, true)
	d.Silence()
	waitFor(t, c)
	p.check(t, false, false)
}

type queuedAnnouncementSpeaker struct {
	fake
	queued atomic.Int32
}

func (p *queuedAnnouncementSpeaker) Queued() int { return int(p.queued.Load()) }
func (p *queuedAnnouncementSpeaker) Drain()      { p.queued.Store(0) }

func TestAnnouncementDuckingLastsUntilForegroundQueueDrains(t *testing.T) {
	for _, failed := range []bool{false, true} {
		speaker := &queuedAnnouncementSpeaker{}
		speaker.queued.Store(48)
		d := NewDriver(speaker)
		p := &announcementBackground{mix: true}
		d.Backgrounds().Took(p)
		failure := errors.New("failed after preannouncement was queued")
		c := d.Announce(func(context.Context, *queuedAnnouncementSpeaker) error {
			if failed {
				return failure
			}
			return nil
		})
		t.Cleanup(d.Silence)
		time.Sleep(100 * time.Millisecond)
		select {
		case <-c.Done():
			t.Fatal("announcement finished with queued voice audio")
		default:
		}
		p.check(t, false, true)
		speaker.queued.Store(0)
		waitFor(t, c)
		p.check(t, false, false)
		if failed && !errors.Is(c.Err(), failure) {
			t.Fatalf("error lost after draining: %v", c.Err())
		}
	}
}
