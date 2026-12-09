package call

import (
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/rtc"
)

type shownPicture struct {
	mu     sync.Mutex
	shown  []time.Duration
	at     []time.Time
	closed bool
}

func (p *shownPicture) Show(f rtc.Frame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shown = append(p.shown, f.PTS)
	p.at = append(p.at, time.Now())
}
func (*shownPicture) Update(Shown)                     {}
func (*shownPicture) Stats() (remote, self LayerStats) { return LayerStats{}, LayerStats{} }

func (p *shownPicture) Close() { p.mu.Lock(); p.closed = true; p.mu.Unlock() }

func (p *shownPicture) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.shown)
}

func TestRemoteVideoWaitsForTheCallAudiosLead(t *testing.T) {
	inner := &shownPicture{}
	lead := 80 * time.Millisecond
	h := holdPicture(inner, func() time.Duration { return lead })
	sent := time.Now()
	for i := range 3 {
		h.Show(rtc.Frame{PTS: time.Duration(i)})
	}
	until := time.Now().Add(2 * time.Second)
	for inner.count() < 3 && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
	}
	h.Close()

	inner.mu.Lock()
	defer inner.mu.Unlock()
	if len(inner.shown) != 3 {
		t.Fatalf("%d frames shown, want 3", len(inner.shown))
	}
	for i, pts := range inner.shown {
		if pts != time.Duration(i) {
			t.Errorf("frame %d shown out of order: %v", i, inner.shown)
		}
	}
	if early := inner.at[0].Sub(sent); early < lead {
		t.Errorf("the first frame was shown %v after it came, before the audio's %v", early, lead)
	}
	if !inner.closed {
		t.Error("closing the hold left the picture open")
	}
}

func TestClosingTheHoldDropsWhatIsWaiting(t *testing.T) {
	inner := &shownPicture{}
	h := holdPicture(inner, func() time.Duration { return time.Hour })
	h.Show(rtc.Frame{})
	h.Close()
	h.Show(rtc.Frame{})
	if n := inner.count(); n != 0 {
		t.Errorf("%d frames shown after the call closed", n)
	}
}
