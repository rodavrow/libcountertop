package avrcp

import "testing"

func reply(t *testing.T, asked Transport, p PDU, code byte) Transport {
	t.Helper()
	return Transport{Label: asked.Label, Type: MessageResponse, Payload: p.Frame(code).Marshal()}
}

func TestARemoteAsksOnceAndStaysRelativeWithoutVolumeEvents(t *testing.T) {
	var r Remote
	first := r.Start()
	if len(first) != 1 || len(r.Start()) != 0 {
		t.Fatalf("start asked %d then again", len(first))
	}
	got := r.Receive(reply(t, first[0], PDU{
		ID:     PDUGetCapabilities,
		Params: []byte{CapabilityEvents, 1, EventTrackChanged},
	}, Stable), func() int { return 50 })
	if len(got) != 0 || r.Absolute() {
		t.Errorf(
			"a speaker without volume events got %d messages, absolute %v",
			len(got),
			r.Absolute(),
		)
	}
	if len(r.Set(30)) != 0 {
		t.Error("a volume was sent to a speaker without absolute volume")
	}
}

func TestARemoteSetsTheSpeakerAndHearsOnlyItsChanges(t *testing.T) {
	var heard []int
	r := Remote{Heard: func(p int) { heard = append(heard, p) }}
	start := r.Start()
	next := r.Receive(reply(t, start[0], PDU{
		ID:     PDUGetCapabilities,
		Params: []byte{CapabilityEvents, 1, EventVolume},
	}, Stable), func() int { return 40 })
	if !r.Absolute() || len(next) != 2 {
		t.Fatalf("absolute %v, %d follow-ups", r.Absolute(), len(next))
	}
	register, set := next[0], next[1]

	r.Receive(reply(t, register, PDU{
		ID:     PDURegisterNotification,
		Params: []byte{EventVolume, Volume(90)},
	}, Interim), nil)
	r.Receive(reply(t, set, SetAbsoluteVolume(Volume(40)), Accepted), nil)
	if len(heard) != 0 {
		t.Errorf("the speaker's own state before our level was heard as %v", heard)
	}
	if len(r.Set(40)) != 0 {
		t.Error("the level the speaker already has was sent again")
	}

	again := r.Receive(reply(t, register, PDU{
		ID:     PDURegisterNotification,
		Params: []byte{EventVolume, Volume(25)},
	}, Changed), nil)
	if len(heard) != 1 || heard[0] != 25 {
		t.Errorf("turning the speaker to 25%% was heard as %v", heard)
	}
	if len(again) != 1 {
		t.Errorf("a changed notification was followed by %d registrations", len(again))
	}
	if len(r.Set(25)) != 0 {
		t.Error("the speaker's own change was echoed back to it")
	}
	if len(r.Set(60)) != 1 {
		t.Error("a new main volume did not reach the speaker")
	}
}
