package streamhub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
)

func described() []Track {
	return []Track{
		{ID: "0x102", Label: "English (MP2)", Language: "eng"},
		{ID: "0x101", Label: "English – Audio description (MP2)", Language: "eng"},
	}
}

func (h *hub) offer(tracks []Track) {
	h.mu.Lock()
	h.tracks = tracks
	h.mu.Unlock()
}

func TestStartingReadsTheTracksAndTheOnePlaying(t *testing.T) {
	h := newHub(t)
	h.offer(described())
	s, err := h.client().Start(context.Background(), "1:0:1:A", "0x101")
	if err != nil {
		t.Fatal(err)
	}
	if s.Track != "0x101" || !slices.Equal(s.Tracks, described()) {
		t.Errorf("playing %q of %+v", s.Track, s.Tracks)
	}
}

func TestStartingWithNoChoiceLeavesTheTrackOutOfTheRequest(t *testing.T) {
	h := newHub(t)
	if _, err := h.client().Start(context.Background(), "1:0:1:A", ""); err != nil {
		t.Fatal(err)
	}
	if got := h.called(); !slices.Equal(got, []string{"start 1:0:1:A"}) {
		t.Errorf("the server saw %v", got)
	}
}

func TestAnOlderServerOffersNoTracks(t *testing.T) {
	h := newHub(t)
	s, err := h.client().Start(context.Background(), "1:0:1:A", "0x101")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID == "" || s.Track != "" || len(s.Tracks) != 0 {
		t.Errorf("got %+v", s)
	}
}

func TestANullTrackIsNoTrack(t *testing.T) {
	h := newHub(t)
	h.on("/hls/start", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(
			`{"sessionId":"h1","playlist":"/p","audioTrack":null,"audioTracks":[]}`))
	})
	s, err := h.client().Start(context.Background(), "1:0:1:A", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Track != "" || len(s.Tracks) != 0 {
		t.Errorf("got %+v", s)
	}
}

func TestSwitchingTheTrackStartsTheChannelAgainWithIt(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	_ = r.player.Play(channel("A"))
	if err := r.player.Switch("1:0:1:A", "0x101"); err != nil {
		t.Fatal(err)
	}
	want := []string{"start 1:0:1:A", "stop 1:0:1:A", "start 1:0:1:A track 0x101"}
	if got := r.hub.called(); !slices.Equal(got, want) {
		t.Errorf("the server saw %v, want %v", got, want)
	}
	if tracks, on := r.player.Tracks(); on != "0x101" || len(tracks) != 2 {
		t.Errorf("playing %q of %+v", on, tracks)
	}
}

func TestSwitchingToTheTrackThatIsPlayingDoesNothing(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	_ = r.player.Play(channel("A"))
	_ = r.player.Switch("1:0:1:A", "0x102")
	if got := r.hub.called(); len(got) != 1 {
		t.Errorf("the server saw %v", got)
	}
}

func TestSwitchingAChannelThatWasLeftDoesNothing(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	_ = r.player.Play(channel("B"))
	_ = r.player.Switch("1:0:1:A", "0x101")
	if got := r.hub.called(); len(got) != 1 {
		t.Errorf("the server saw %v", got)
	}
}

func TestAnUnknownTrackShowsTheOneTheServerFellBackTo(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	now := channel("A")
	now.Track = "0x999"
	_ = r.player.Play(now)
	if _, on := r.player.Tracks(); on != "0x102" {
		t.Errorf("playing %q, want the default", on)
	}
}

func TestNothingPlayingHasNoTracks(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	_ = r.player.Play(channel("A"))
	r.player.Stop()
	if tracks, on := r.player.Tracks(); len(tracks) != 0 || on != "" {
		t.Errorf("playing %q of %+v", on, tracks)
	}
}

func TestResumingKeepsTheTrack(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	r.screen.set(func(f *fakeScreen) { f.shown = true })
	now := channel("A")
	now.Track = "0x101"
	_ = r.player.Play(now)
	r.screen.set(func(f *fakeScreen) { f.paused = true })
	r.until("pausing freed the session", func() bool { return r.hub.sessionsLive() == 0 })
	r.screen.set(func(f *fakeScreen) { f.paused = false })
	r.until("resuming loaded it again", func() bool { return len(r.screen.media()) == 2 })
	if got := r.hub.called(); got[len(got)-1] != "start 1:0:1:A track 0x101" {
		t.Errorf("the server saw %v", got)
	}
}

func TestARetryKeepsTheTrack(t *testing.T) {
	r := newRig(t)
	r.hub.offer(described())
	r.screen.set(func(f *fakeScreen) { f.failed = errors.New("segment gone") })
	now := channel("A")
	now.Track = "0x101"
	_ = r.player.Play(now)
	r.until("the player gave up", func() bool {
		_, _, ok := r.player.Failed()
		return ok
	})
	starts := 0
	for _, c := range r.hub.called() {
		if c == "start 1:0:1:A track 0x101" {
			starts++
		}
	}
	if starts != 2 {
		t.Errorf("%d starts with the track, want 2: %v", starts, r.hub.called())
	}
}

func TestAPickedTrackIsRememberedForItsChannelOnly(t *testing.T) {
	b := newBench(t, signedIn())
	b.hub.offer(described())
	cs := Tunable(b.channels())
	_ = b.s.Watch(bq, cs[0])
	if err := b.s.PickTrack(cs[0].Ref, "0x101"); err != nil {
		t.Fatal(err)
	}
	_ = b.s.Watch(bq, cs[1])
	_ = b.s.Watch(bq, cs[0])
	want := []string{
		"start 1:0:1:A", "stop 1:0:1:A", "start 1:0:1:A track 0x101",
		"stop 1:0:1:A", "start 1:0:1:B",
		"stop 1:0:1:B", "start 1:0:1:A track 0x101",
	}
	if got := b.hub.called(); !slices.Equal(got, want) {
		t.Errorf("the server saw %v, want %v", got, want)
	}
}
