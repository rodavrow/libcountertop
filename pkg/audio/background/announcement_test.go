package background

import "testing"

type mixingProducer struct{ producer }

func (*mixingProducer) MixAnnouncements() bool { return true }

func TestAnnouncementDuckingDoesNotReleaseConversationDucking(t *testing.T) {
	for _, conversationFirst := range []bool{false, true} {
		a := &Arbiter{}
		p := &mixingProducer{}
		a.Took(p)
		var release func()
		if conversationFirst {
			release = a.Duck()
		}
		a.Hold(Shared)
		if !p.quiet() || p.held() || !a.Owns(p) {
			t.Fatal("announcement did not duck the active mixer")
		}
		if !conversationFirst {
			release = a.Duck()
		}
		a.Hold(Free)
		if !p.quiet() {
			t.Fatal("announcement released a conversation's ducking")
		}
		release()
		if p.quiet() || p.held() {
			t.Fatal("ducking outlived both reasons")
		}
	}
}

func TestConversationEndingDoesNotReleaseAnnouncementDucking(t *testing.T) {
	a := &Arbiter{}
	p := &mixingProducer{}
	a.Took(p)
	release := a.Duck()
	a.Hold(Shared)
	release()
	if !p.quiet() || p.held() {
		t.Fatal("conversation ending interrupted the announcement's music")
	}
	a.Hold(Free)
	if p.quiet() {
		t.Fatal("music remained ducked")
	}
}

func TestOneDuckEndingKeepsAnotherDucked(t *testing.T) {
	a := &Arbiter{}
	p := &producer{}
	a.Took(p)
	timer := a.Duck()
	conversation := a.Duck()
	conversation()
	if !p.quiet() {
		t.Fatal("a conversation ending unducked music under a ringing timer")
	}
	timer()
	if p.quiet() {
		t.Fatal("music stayed ducked after both ended")
	}
}

func TestReleasingTwiceCountsOnce(t *testing.T) {
	a := &Arbiter{}
	p := &producer{}
	a.Took(p)
	alarm := a.Duck()
	call := a.Duck()
	call()
	call()
	if !p.quiet() {
		t.Fatal("a second release of one duck undid another")
	}
	alarm()
	if p.quiet() {
		t.Fatal("music stayed ducked after every duck was released")
	}
}

func TestSharedHoldStandsDownWhatCannotMix(t *testing.T) {
	a := &Arbiter{}
	first, second := &mixingProducer{}, &mixingProducer{}
	queued := &producer{}
	a.Took(first)
	a.Hold(Shared)
	a.Took(queued)
	if !queued.held() || a.Owns(queued) || !first.held() {
		t.Fatal("a queued source played during an announcement")
	}
	a.Took(second)
	if second.held() || !second.quiet() || !a.Owns(second) || !first.held() {
		t.Fatal("a mixer starting mid-announcement did not come in ducked and heard")
	}
	a.Hold(Exclusive)
	if !second.held() {
		t.Fatal("an exclusive hold left the mixer playing")
	}
	a.Hold(Free)
	if second.held() || second.quiet() {
		t.Fatal("the mixer did not come back at full volume")
	}
	a.Gave(second)
	if queued.held() || !first.held() {
		t.Fatal("the source stack changed")
	}
}
