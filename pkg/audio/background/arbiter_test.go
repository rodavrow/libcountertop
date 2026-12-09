package background

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

type producer struct {
	mu   sync.Mutex
	down bool
}

func (p *producer) Stand(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
}

func (p *producer) held() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.down
}

type speaker struct {
	ducked atomic.Bool
	told   atomic.Int32
}

func (s *speaker) duck(on bool) {
	s.ducked.Store(on)
	s.told.Add(1)
}

func (s *speaker) quiet() bool { return s.ducked.Load() }

func arbiter() (*Arbiter, *speaker) {
	s := &speaker{}
	return &Arbiter{Ducked: s.duck}, s
}

func TestNewestProducerIsTheOneHeard(t *testing.T) {
	a := &Arbiter{}
	group, track := &producer{}, &producer{}

	a.Took(group)
	a.Took(track)

	if !group.held() {
		t.Error("the group kept playing under the track that displaced it")
	}
	if track.held() {
		t.Error("the track that just started was stood down")
	}
	if a.Playing() != track {
		t.Error("the track is not the one being heard")
	}
}

func TestWhatWasInterruptedCarriesOn(t *testing.T) {
	a := &Arbiter{}
	group, track := &producer{}, &producer{}

	a.Took(group)
	a.Took(track)
	a.Gave(track)

	if group.held() {
		t.Error("the group never came back: still standing down with nothing above it")
	}
	if a.Playing() != group {
		t.Error("the group is not the one being heard again")
	}
}

func TestFinishingUnderneathChangesNothing(t *testing.T) {
	a := &Arbiter{}
	group, track := &producer{}, &producer{}

	a.Took(group)
	a.Took(track)
	a.Gave(group)

	if track.held() {
		t.Error("the track was stood down when something beneath it finished")
	}
	if a.Playing() != track {
		t.Error("the track stopped being the one heard")
	}
}

func TestTheHoldWinsOverAHandover(t *testing.T) {
	a := &Arbiter{}
	group, track := &producer{}, &producer{}
	a.Took(group)

	a.Hold(Exclusive)
	if !group.held() {
		t.Fatal("the group ignored the speaker being taken")
	}

	a.Took(track)
	if !track.held() {
		t.Error("a track that started while the speaker was held began playing")
	}

	a.Hold(Free)
	if track.held() {
		t.Error("the track never started: still standing down after the hold ended")
	}
}

func TestDuckingTellsTheSpeakerOnceEachWay(t *testing.T) {
	a, s := arbiter()
	a.Took(&producer{})
	a.Took(&producer{})

	release := a.Duck()
	if !s.quiet() || s.told.Load() != 1 {
		t.Errorf("ducked %v after %d calls, want ducked after one", s.quiet(), s.told.Load())
	}

	release()
	if s.quiet() || s.told.Load() != 2 {
		t.Errorf("ducked %v after %d calls, want unducked after two", s.quiet(), s.told.Load())
	}
}

func TestPlayingFollowsWhatIsHeardAndWhetherItIsPaused(t *testing.T) {
	var said []bool
	a := &Arbiter{Sounding: func(on bool) { said = append(said, on) }}
	track := &producer{}

	a.Took(track)
	a.Paused(track, true)
	a.Paused(track, false)
	a.Gave(track)
	a.Hold(Shared)
	a.Hold(Free)

	want := []bool{true, false, true, false, true, false}
	if !slices.Equal(said, want) {
		t.Errorf("told %v, want %v", said, want)
	}
}

func TestAPausedProducerUnderneathDoesNotCount(t *testing.T) {
	var on bool
	a := &Arbiter{Sounding: func(v bool) { on = v }}
	group, track := &producer{}, &producer{}
	a.Took(group)
	a.Took(track)
	a.Paused(group, true)
	if !on {
		t.Error("pausing what is underneath silenced the track being heard")
	}
	a.Paused(track, true)
	if on {
		t.Error("with the heard track paused, the arbiter still says playing")
	}
}

func TestAProducerStartingMidTurnLeavesTheDuckAlone(t *testing.T) {
	a, s := arbiter()
	a.Duck()

	a.Took(&producer{})

	if !s.quiet() || s.told.Load() != 1 {
		t.Error("a track that started mid-turn changed the duck")
	}
}

func TestStartingTwiceLeavesOneEntry(t *testing.T) {
	a := &Arbiter{}
	group := &producer{}

	a.Took(group)
	a.Took(group)
	a.Gave(group)

	if a.Playing() != nil {
		t.Error("a duplicate entry outlived the producer that finished")
	}
}

func TestAResumingTrackRetakingTheSpeakerIsNotHeldTwice(t *testing.T) {
	a := &Arbiter{}
	track := &producer{}
	a.Took(track)

	a.Hold(Exclusive)
	if !track.held() {
		t.Fatal("the track ignored the speaker being taken")
	}

	a.Took(track)
	if !track.held() {
		t.Error("a track must stay stood down while the speaker is held")
	}

	a.Hold(Free)
	if track.held() {
		t.Error("the track never came back: still standing down after the hold ended")
	}
}

func TestARetakeAfterGivingBackDuringAHoldIsNotHeldTwice(t *testing.T) {
	a := &Arbiter{}
	track := &producer{}
	a.Took(track)

	a.Hold(Exclusive)
	if !track.held() {
		t.Fatal("the track ignored the speaker being taken")
	}

	a.Gave(track)
	a.Took(track)
	if !track.held() {
		t.Error("a track must stay stood down while the speaker is held")
	}

	a.Hold(Free)
	if track.held() {
		t.Error("the track never came back: still standing down after the hold ended")
	}
}

func TestARetakeIsHeardRatherThanLeftStandingDown(t *testing.T) {
	a := &Arbiter{}
	stream, spin := &producer{}, &producer{}

	a.Took(stream)
	a.Took(spin)
	a.Took(stream)

	if stream.held() {
		t.Error(
			"the producer that took the speaker back is still standing down, so nothing is audible",
		)
	}
	if !spin.held() {
		t.Error("the producer it took over from is still playing")
	}
	if a.Playing() != stream {
		t.Error("the one being heard is not the one that took the speaker last")
	}
}

func TestTheQueueBelongsToWhateverIsBeingHeard(t *testing.T) {
	a := &Arbiter{}
	track, spin := &producer{}, &producer{}

	a.Took(track)
	if !a.Owns(track) {
		t.Error("the only producer does not own the queue it is filling")
	}

	a.Hold(Exclusive)
	if a.Owns(track) {
		t.Error("the queue is not the producer's while the speaker is held")
	}
	a.Hold(Free)

	a.Took(spin)
	if a.Owns(track) {
		t.Error("the queue belongs to what took over, not to what stood down for it")
	}
	if !a.Owns(spin) {
		t.Error("the producer being heard does not own the queue")
	}

	a.Gave(spin)
	a.Gave(track)
	if !a.Owns(track) {
		t.Error("with nothing being heard there is no one else's audio to protect")
	}
}
