package streamhub

import (
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

func (h *hub) called() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.calls...)
}

func (h *hub) sessionsLive() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.live)
}

type fakeScreen struct {
	mu     sync.Mutex
	loaded []cast.Media
	failed error
	shown  bool
	paused bool
	stops  int
	broke  func(error)
}

// die is what the real player does when a stream breaks mid-play: the picture goes and the
// failure is reported through the remote, not through Failed.
func (f *fakeScreen) die(err error) {
	f.mu.Lock()
	f.shown = false
	broke := f.broke
	f.mu.Unlock()
	broke(err)
}

func (f *fakeScreen) Load(m cast.Media, _ time.Duration, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loaded = append(f.loaded, m)
	return nil
}

func (f *fakeScreen) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	return nil
}

func (f *fakeScreen) Failed() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failed
}

func (f *fakeScreen) Shown() (urlplayer.Shown, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return urlplayer.Shown{}, f.shown
}

func (f *fakeScreen) Paused() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.paused
}

func (f *fakeScreen) Ready() bool { return true }

func (f *fakeScreen) set(change func(*fakeScreen)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeScreen) media() []cast.Media {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]cast.Media(nil), f.loaded...)
}

func (p *Player) seen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing != nil && p.playing.seen
}

type rig struct {
	t       *testing.T
	hub     *hub
	screen  *fakeScreen
	player  *Player
	changed chan struct{}
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, hub: newHub(t), screen: &fakeScreen{}, changed: make(chan struct{}, 1)}
	r.player = NewPlayer(PlayerOptions{Changed: func() {
		select {
		case r.changed <- struct{}{}:
		default:
		}
	}}, r.hub.client())
	r.player.open = func(_ func(), broke func(error)) screen {
		r.screen.broke = broke
		return r.screen
	}
	r.player.tick, r.player.retryAfter = time.Millisecond, time.Millisecond
	t.Cleanup(r.player.Stop)
	return r
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	late := time.After(5 * time.Second)
	for !ok() {
		select {
		case <-r.changed:
		case <-time.After(time.Millisecond):
		case <-late:
			r.t.Fatalf("never happened: %s; the server saw %v", what, r.hub.called())
		}
	}
}

func channel(name string) Playing {
	return Playing{Bouquet: "bq", Channel: Channel{Ref: "1:0:1:" + name, Name: name, Number: 1}}
}

func TestPlayingStartsASessionAndLoadsItsPlaylist(t *testing.T) {
	r := newRig(t)
	if err := r.player.Play(channel("A")); err != nil {
		t.Fatal(err)
	}
	media := r.screen.media()
	if len(media) != 1 {
		t.Fatalf("%d loads, want 1", len(media))
	}
	m := media[0]
	if m.URL() != r.hub.URL+"/hls/h1/index.m3u8" || !m.Live || m.ContentType != hlsType ||
		m.Metadata.Title != "A" {
		t.Errorf("loaded %+v", m)
	}
	if now, ok := r.player.Now(); !ok || now.Channel.Name != "A" {
		t.Errorf("now = %+v, %v", now, ok)
	}
}

func TestAZapStopsTheOldSessionBeforeStartingTheNext(t *testing.T) {
	r := newRig(t)
	_ = r.player.Play(channel("A"))
	_ = r.player.Play(channel("B"))
	want := []string{"start 1:0:1:A", "stop 1:0:1:A", "start 1:0:1:B"}
	if got := r.hub.called(); !slices.Equal(got, want) {
		t.Errorf("the server saw %v, want %v", got, want)
	}
}

func TestStoppingStopsTheSession(t *testing.T) {
	r := newRig(t)
	_ = r.player.Play(channel("A"))
	r.player.Stop()
	if n := r.hub.sessionsLive(); n != 0 {
		t.Errorf("%d sessions left on the server", n)
	}
	if _, ok := r.player.Now(); ok {
		t.Error("still playing after Stop")
	}
}

func TestAZapDuringAStartWaitsForItAndStopsItFirst(t *testing.T) {
	r := newRig(t)
	hold := make(chan struct{})
	r.hub.mu.Lock()
	r.hub.hold = hold
	r.hub.mu.Unlock()
	first := make(chan error, 1)
	go func() { first <- r.player.Play(channel("A")) }()
	r.until("the first start reached the server", func() bool { return len(r.hub.called()) == 1 })
	second := make(chan error, 1)
	go func() { second <- r.player.Play(channel("B")) }()
	r.until("the second play is the one starting", func() bool {
		now, ok := r.player.Starting()
		return ok && now.Channel.Name == "B"
	})
	if got := r.hub.called(); len(got) != 1 {
		t.Fatalf("the second start did not wait for the first: %v", got)
	}
	close(hold)
	if err := <-first; err != nil {
		t.Errorf("the superseded play: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	want := []string{"start 1:0:1:A", "stop 1:0:1:A", "start 1:0:1:B"}
	if got := r.hub.called(); !slices.Equal(got, want) {
		t.Errorf("the server saw %v, want %v", got, want)
	}
	if now, _ := r.player.Now(); now.Channel.Name != "B" {
		t.Errorf("playing %q, want B", now.Channel.Name)
	}
	if media := r.screen.media(); len(media) != 1 {
		t.Errorf("%d playlists loaded, want only B's", len(media))
	}
}

func TestAZapPassedOverWhileWaitingNeverStarts(t *testing.T) {
	r := newRig(t)
	hold := make(chan struct{})
	r.hub.mu.Lock()
	r.hub.hold = hold
	r.hub.mu.Unlock()
	done := make(chan error, 3)
	go func() { done <- r.player.Play(channel("A")) }()
	r.until("A reached the server", func() bool { return len(r.hub.called()) == 1 })
	go func() { done <- r.player.Play(channel("B")) }()
	r.until("B is waiting", func() bool {
		now, ok := r.player.Starting()
		return ok && now.Channel.Name == "B"
	})
	go func() { done <- r.player.Play(channel("C")) }()
	r.until("C is waiting", func() bool {
		now, ok := r.player.Starting()
		return ok && now.Channel.Name == "C"
	})
	close(hold)
	for range 3 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	want := []string{"start 1:0:1:A", "stop 1:0:1:A", "start 1:0:1:C"}
	if got := r.hub.called(); !slices.Equal(got, want) {
		t.Errorf("the server saw %v, want %v", got, want)
	}
}

func TestARetryForAChannelThatWasLeftDoesNothing(t *testing.T) {
	r := newRig(t)
	_ = r.player.Play(channel("A"))
	r.player.mu.Lock()
	left := r.player.playing
	r.player.mu.Unlock()
	_ = r.player.Play(channel("B"))
	before := len(r.hub.called())
	if err := r.player.play(left.now, 1, left); err != nil {
		t.Fatal(err)
	}
	if got := r.hub.called(); len(got) != before {
		t.Errorf("a stale retry reached the server: %v", got)
	}
	if now, _ := r.player.Now(); now.Channel.Name != "B" {
		t.Errorf("playing %q, want B", now.Channel.Name)
	}
}

func TestAStreamThatDiesMidPlayIsStartedAgainOnce(t *testing.T) {
	r := newRig(t)
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	_ = r.player.Play(channel("A"))
	r.until("the picture showed", func() bool { return r.player.seen() })
	r.screen.die(errors.New("segments stopped"))
	r.until("it was started again", func() bool { return len(r.screen.media()) == 2 })
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	r.until("the picture showed again", func() bool { return r.player.seen() })
	r.screen.die(errors.New("segments stopped"))
	r.until("the player gave up", func() bool {
		_, _, ok := r.player.Failed()
		return ok
	})
	if media := r.screen.media(); len(media) != 2 {
		t.Errorf("%d loads, want 2", len(media))
	}
	if n := r.hub.sessionsLive(); n != 0 {
		t.Errorf("%d sessions left on the server", n)
	}
}

func TestStoppingForgetsAFailure(t *testing.T) {
	r := newRig(t)
	r.hub.on("/hls/start", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	_ = r.player.Play(channel("A"))
	if _, _, ok := r.player.Failed(); !ok {
		t.Fatal("no failure to forget")
	}
	r.player.Stop()
	if _, _, ok := r.player.Failed(); ok {
		t.Error("a failure outlived Stop")
	}
}

func TestAFailureIsForgottenAfterAWhile(t *testing.T) {
	r := newRig(t)
	r.player.failFor = time.Millisecond
	r.hub.on("/hls/start", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	_ = r.player.Play(channel("A"))
	r.until("the failure was forgotten", func() bool {
		_, _, ok := r.player.Failed()
		return !ok
	})
}

func TestLeavingAPausedChannelLetsItGo(t *testing.T) {
	r := newRig(t)
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	_ = r.player.Play(channel("A"))
	r.until("the picture showed", func() bool { return r.player.seen() })
	r.screen.set(func(f *fakeScreen) { f.paused = true })
	r.until("pausing freed the session", func() bool { return r.hub.sessionsLive() == 0 })
	r.screen.set(func(f *fakeScreen) { f.shown = false })
	r.until("the channel was let go", func() bool {
		_, ok := r.player.Now()
		return !ok
	})
	if got := len(r.screen.media()); got != 1 {
		t.Errorf("%d loads, want 1: leaving must not start it again", got)
	}
}

func TestABusyReceiverIsErrBusy(t *testing.T) {
	r := newRig(t)
	r.hub.on("/hls/start", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"Stream did not start in time"}`))
	})
	err := r.player.Play(channel("A"))
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	if now, why, ok := r.player.Failed(); !ok || now.Channel.Name != "A" ||
		!errors.Is(why, ErrBusy) {
		t.Errorf("failed = %+v, %v, %v", now, why, ok)
	}
	if _, ok := r.player.Starting(); ok {
		t.Error("still starting after the failure")
	}
}

func TestAFailedStreamIsStartedAgainOnce(t *testing.T) {
	r := newRig(t)
	r.screen.set(func(f *fakeScreen) { f.failed = errors.New("segment gone") })
	_ = r.player.Play(channel("A"))
	r.until("the player gave up", func() bool {
		_, _, ok := r.player.Failed()
		return ok
	})
	starts := 0
	for _, c := range r.hub.called() {
		if c == "start 1:0:1:A" {
			starts++
		}
	}
	if starts != 2 {
		t.Errorf("%d starts, want 2: %v", starts, r.hub.called())
	}
	if n := r.hub.sessionsLive(); n != 0 {
		t.Errorf("%d sessions left on the server", n)
	}
}

func TestOtherMediaTakingOverStopsTheSession(t *testing.T) {
	r := newRig(t)
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	_ = r.player.Play(channel("A"))
	r.until("the player saw its picture", func() bool { return r.player.seen() })
	r.screen.set(func(f *fakeScreen) { f.shown = false })
	r.until("the session was stopped", func() bool { return r.hub.sessionsLive() == 0 })
	if _, ok := r.player.Now(); ok {
		t.Error("still playing after other media took over")
	}
}

func TestPausingFreesTheSessionAndResumingStartsItAgain(t *testing.T) {
	r := newRig(t)
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	_ = r.player.Play(channel("A"))
	r.screen.set(func(f *fakeScreen) { f.paused = true })
	r.until("pausing freed the session", func() bool { return r.hub.sessionsLive() == 0 })
	if now, ok := r.player.Now(); !ok || now.Channel.Name != "A" {
		t.Errorf("a paused channel is no longer the one playing: %+v, %v", now, ok)
	}
	r.screen.set(func(f *fakeScreen) { f.paused = false })
	r.until("resuming started it again", func() bool {
		return r.hub.sessionsLive() == 1 && len(r.screen.media()) == 2
	})
}

func TestAFailureFromTheChannelBeforeDoesNotRestartTheNewOne(t *testing.T) {
	r := newRig(t)
	_ = r.player.Play(channel("A"))
	_ = r.player.Play(channel("B"))
	r.screen.broke(errors.New("404 from the session that was stopped"))
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	r.until("B showed", func() bool { return r.player.seen() })
	if got := len(r.screen.media()); got != 2 {
		t.Errorf("%d loads, want 2: A then B, and no restart", got)
	}
	if _, _, failed := r.player.Failed(); failed {
		t.Error("B was marked failed by A's failure")
	}
}
