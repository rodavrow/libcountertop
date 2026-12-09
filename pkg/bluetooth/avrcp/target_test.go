package avrcp

import (
	"slices"
	"testing"
	"time"
)

func asked(t *testing.T, target *Target, label byte, a AVC) AVC {
	t.Helper()
	answers, err := target.Answer(
		Transport{Label: label, Type: MessageCommand, Payload: a.Marshal()},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 1 || answers[0].Label != label || answers[0].Type != MessageResponse {
		t.Fatalf("answered %+v, want one response on label %d", answers, label)
	}
	got, err := ParseAVC(answers[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAPressIsActedOnAndAccepted(t *testing.T) {
	var pressed []byte
	target := &Target{Pressed: func(op byte) { pressed = append(pressed, op) }}

	if got := asked(t, target, 3, PassThrough(OpPause, Pressed)); got.Code != Accepted {
		t.Errorf("a pause press got code %#x, want accepted", got.Code)
	}
	if got := asked(t, target, 4, PassThrough(OpPause, Released)); got.Code != Accepted {
		t.Errorf("a pause release got code %#x, want accepted", got.Code)
	}
	if len(pressed) != 1 || pressed[0] != OpPause {
		t.Errorf("acted on %v, want one pause", pressed)
	}
}

func TestEveryQuestionGetsAnAnswer(t *testing.T) {
	target := &Target{}
	volume := SetAbsoluteVolume(40).Frame(Control)
	if got := asked(t, target, 7, volume); got.Code != NotImplemented {
		t.Errorf("an unsupported question got code %#x, want not implemented", got.Code)
	}
	unit := AVC{Code: Status, Subunit: SubunitUnit, SubunitID: 7, Opcode: OpUnitInfo,
		Operands: []byte{0xff, 0xff, 0xff, 0xff, 0xff}}
	if got := asked(t, target, 8, unit); got.Code != Stable || got.Operands[1] != SubunitPanel<<3 {
		t.Errorf("unit info answered %+v", got)
	}
}

func playing(track Track, progress Progress) *Target {
	return &Target{Playing: func() (Track, Progress) { return track, progress }}
}

func pduIn(t *testing.T, a AVC) PDU {
	t.Helper()
	p, err := ParsePDU(a.Operands)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTheSpeakerReadsWhatIsPlaying(t *testing.T) {
	track := Track{Title: "Misty", Artist: "Beegie Adair", Album: "Jazz", Duration: 3 * time.Minute}
	target := playing(track, Progress{Length: 3 * time.Minute, Position: 42 * time.Second,
		Status: StatusPlaying})

	got := pduIn(t, asked(t, target, 1, GetElementAttributes().Frame(Status)))
	read, err := ParseElementAttributes(got.Params)
	if err != nil || read.Title != "Misty" || read.Artist != "Beegie Adair" ||
		read.Album != "Jazz" || read.Duration != 3*time.Minute {
		t.Errorf("the speaker read %+v %v", read, err)
	}

	got = pduIn(t, asked(t, target, 2, GetPlayStatus().Frame(Status)))
	status, err := ParsePlayStatus(got.Params)
	if err != nil || status.Position != 42*time.Second || status.Status != StatusPlaying {
		t.Errorf("play status read %+v %v", status, err)
	}
}

func TestAChangeIsToldOnTheLabelThatAsked(t *testing.T) {
	target := playing(Track{Title: "Misty"}, Progress{Status: StatusPlaying})
	if got := asked(
		t,
		target,
		5,
		RegisterNotification(EventPlaybackStatus, 0).Frame(Notify),
	); got.Code != Interim {
		t.Fatalf("registering for play status got code %#x, want interim", got.Code)
	}
	if got := asked(
		t,
		target,
		6,
		RegisterNotification(EventTrackChanged, 0).Frame(Notify),
	); got.Code != Interim {
		t.Fatalf("registering for track changes got code %#x, want interim", got.Code)
	}

	if told := target.Changed(
		Track{Title: "Misty"},
		Progress{Status: StatusPlaying},
	); len(
		told,
	) != 0 {
		t.Errorf("nothing changed and the speaker was told %d things", len(told))
	}
	told := target.Changed(Track{Title: "Misty"}, Progress{Status: StatusPaused})
	if len(told) != 1 || told[0].Label != 5 {
		t.Fatalf("a pause told %+v, want one change on label 5", told)
	}
	if a, _ := ParseAVC(
		told[0].Payload,
	); a.Code != Changed ||
		pduIn(t, a).Params[1] != StatusPaused {
		t.Errorf("the pause was told as %+v", a)
	}
	told = target.Changed(Track{Title: "Lullaby"}, Progress{Status: StatusPlaying})
	if len(told) != 1 || told[0].Label != 6 {
		t.Errorf("a new track told %+v, want one change on label 6 and no second play status", told)
	}
}

func positionIn(t *testing.T, p PDU) time.Duration {
	t.Helper()
	if len(p.Params) != 5 || p.Params[0] != EventPosition {
		t.Fatalf("not a position: % x", p.Params)
	}
	return time.Duration(uint32(p.Params[1])<<24|uint32(p.Params[2])<<16|
		uint32(p.Params[3])<<8|uint32(p.Params[4])) * time.Millisecond
}

func TestThePositionIsToldAtTheIntervalTheSpeakerAsked(t *testing.T) {
	track := Track{Title: "Misty"}
	progress := Progress{Position: 30 * time.Second, Status: StatusPlaying}
	target := &Target{}
	target.Playing = func() (Track, Progress) { return track, progress }

	interim := asked(t, target, 5, RegisterNotification(EventPosition, 2).Frame(Notify))
	if got := positionIn(t, pduIn(t, interim)); got != 30*time.Second || interim.Code != Interim {
		t.Fatalf("registering answered %v with code %#x", got, interim.Code)
	}
	if got := time.Until(target.PositionDue()); got <= time.Second || got > 2*time.Second {
		t.Errorf("the speaker asked every 2 s and the next position is due in %v", got)
	}

	if out := target.Changed(track, progress); len(out) != 0 {
		t.Error("the position was told again before the interval passed")
	}

	target.toldAt = target.toldAt.Add(-2 * time.Second)
	progress.Position = 32 * time.Second
	out := target.Changed(track, progress)
	if len(out) != 1 || out[0].Label != 5 {
		t.Fatalf("after the interval: %+v", out)
	}
	frame, _ := ParseAVC(out[0].Payload)
	if got := positionIn(t, pduIn(t, frame)); got != 32*time.Second || frame.Code != Changed {
		t.Errorf("told %v with code %#x", got, frame.Code)
	}
}

func TestASeekOrPauseIsToldAtOnceAndPausedStopsTheClock(t *testing.T) {
	track := Track{Title: "Misty"}
	progress := Progress{Position: 30 * time.Second, Status: StatusPlaying}
	target := &Target{}
	target.Playing = func() (Track, Progress) { return track, progress }

	asked(t, target, 5, RegisterNotification(EventPosition, 10).Frame(Notify))
	progress.Position = 90 * time.Second
	if out := target.Changed(track, progress); len(out) != 1 {
		t.Fatalf("a seek was told %d times", len(out))
	}

	asked(t, target, 6, RegisterNotification(EventPosition, 10).Frame(Notify))
	progress.Status = StatusPaused
	out := target.Changed(track, progress)
	if !slices.ContainsFunc(out, func(m Transport) bool { return m.Label == 6 }) {
		t.Error("pausing was not told to the position watcher")
	}
	asked(t, target, 7, RegisterNotification(EventPosition, 10).Frame(Notify))
	if got := target.PositionDue(); !got.IsZero() {
		t.Errorf("while paused a position is due at %v", got)
	}
}

func TestANewQueueIsToldToTheSpeakerThatAsked(t *testing.T) {
	list := []Track{{Title: "Misty"}}
	target := &Target{Listing: func() []Track { return list }}
	target.Playing = func() (Track, Progress) { return Track{Title: "Aja"}, Progress{} }

	if got := asked(
		t,
		target,
		9,
		RegisterNotification(EventNowPlaying, 0).Frame(Notify),
	); got.Code != Interim {
		t.Fatalf("registering answered code %#x", got.Code)
	}
	if out := target.Changed(Track{Title: "Aja"}, Progress{}); len(out) != 0 {
		t.Error("an unchanged queue was told")
	}
	list = append(list, Track{Title: "Wonderful"})
	out := target.Changed(Track{Title: "Aja"}, Progress{})
	if len(out) != 1 || out[0].Label != 9 {
		t.Fatalf("a new queue was told as %+v", out)
	}
}

func TestCoversArrivingForTheQueueAreToldToTheSpeaker(t *testing.T) {
	list := []Track{{Title: "Misty"}}
	target := &Target{Listing: func() []Track { return list }}
	target.Playing = func() (Track, Progress) { return Track{Title: "Aja"}, Progress{} }
	asked(t, target, 4, RegisterNotification(EventNowPlaying, 0).Frame(Notify))

	list = []Track{{Title: "Misty", Art: "1000001"}}
	out := target.Changed(Track{Title: "Aja"}, Progress{})
	if len(out) != 1 || out[0].Label != 4 {
		t.Fatalf("a cover for a queued track was told as %+v", out)
	}
}

func TestAPickFromTheSpeakerPlaysThatItem(t *testing.T) {
	picked := -1
	target := &Target{
		Listing: func() []Track { return []Track{{Title: "Misty"}, {Title: "Aja"}} },
		Pick:    func(i int) { picked = i },
	}
	c := New()
	asks, err := c.PlayItem(2, 0)
	if err != nil || len(asks) != 1 {
		t.Fatalf("PlayItem built %d messages, %v", len(asks), err)
	}
	answers, err := target.Answer(asks[0])
	if err != nil || len(answers) != 1 {
		t.Fatalf("the target answered %d messages, %v", len(answers), err)
	}
	if picked != 1 {
		t.Errorf("picking item 2 played index %d", picked)
	}
	if got, _ := ParseAVC(answers[0].Payload); got.Code != Accepted {
		t.Errorf("the pick was answered with code %#x", got.Code)
	}
	if _, err := c.Receive(answers[0]); err != nil {
		t.Errorf("the controller could not take the answer: %v", err)
	}
}

func TestAnUnansweredRequestGivesItsLabelBack(t *testing.T) {
	c := New()
	for range 16 {
		if _, err := c.Attributes(AttrTitle); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Attributes(AttrTitle); err == nil {
		t.Fatal("a seventeenth request went out with every label waiting")
	}
	for label := range c.sent {
		c.sent[label] = c.sent[label].Add(-answerWithin)
	}
	if _, err := c.Attributes(AttrTitle); err != nil {
		t.Errorf("requests nobody answered still hold their labels: %v", err)
	}
}

func TestAWaitingNotificationKeepsItsLabel(t *testing.T) {
	c := New()
	out, err := c.register(EventTrackChanged)
	if err != nil || len(out) != 1 {
		t.Fatalf("registering built %d messages, %v", len(out), err)
	}
	label := out[0].Label
	c.sent[label] = c.sent[label].Add(-time.Hour)
	if !c.busy(label, time.Now()) {
		t.Error("a notification still waiting for its change lost its label")
	}
}

func TestResponsesFromTheFarEndAreNotAnswered(t *testing.T) {
	target := &Target{}
	answers, err := target.Answer(Transport{Label: 1, Type: MessageResponse,
		Payload: PassThrough(OpPlay, Pressed).Marshal()})
	if err != nil || len(answers) != 0 {
		t.Errorf("a response was answered: %+v %v", answers, err)
	}
}
