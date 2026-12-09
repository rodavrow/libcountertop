package avdtp

import (
	"testing"
	"time"
)

func TestASinkReportsItsDelay(t *testing.T) {
	s := NewSourceServer(1)
	var told *Endpoint
	s.Delayed = func(e *Endpoint) { told = e }

	report := Message{Signal: SignalDelayReport, Data: []byte{AddressTo(1), 0x05, 0xdc}}
	if got := s.Handle(report); got.Type != ResponseReject {
		t.Errorf("a report before configuration came back %+v", got)
	}

	s.Endpoint(1).State = Opened
	if got := s.Handle(report); got.Type != ResponseAccept {
		t.Fatalf("the report came back %+v", got)
	}
	if told == nil || told.Delay != 150*time.Millisecond {
		t.Errorf("the delay read as %v", told)
	}

	caps, _ := ParseCapabilities(s.Handle(Message{Signal: SignalGetCapabilities,
		Data: []byte{AddressTo(1)}}).Data)
	if _, ok := Find(caps, CatDelayReporting); !ok {
		t.Error("the source does not offer delay reporting")
	}
}

func TestConfiguringAsksForReportsOnlyWhenOffered(t *testing.T) {
	for _, delays := range []bool{false, true} {
		caps, err := ParseCapabilities(Configure(2, 1, SourceSBC(), delays)[2:])
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := Find(caps, CatDelayReporting); ok != delays {
			t.Errorf("asked for reports %v when offered %v", ok, delays)
		}
	}
}

func TestChoosingTakesTheBestOfWhatBothOffer(t *testing.T) {
	headphones := SBC{
		Rates:      Rate44100 | Rate48000,
		Channels:   ChannelMono | ChannelStereo,
		Blocks:     Block4 | Block8 | Block12 | Block16,
		Subbands:   Subbands4 | Subbands8,
		Allocation: AllocationSNR | AllocationLoudness,
		MinBitpool: 10,
		MaxBitpool: 35,
	}

	got, err := Choose(headphones, SourceSBC())
	if err != nil {
		t.Fatal(err)
	}
	want := SBC{
		Rates: Rate48000, Channels: ChannelStereo, Blocks: Block16, Subbands: Subbands8,
		Allocation: AllocationLoudness, MinBitpool: 10, MaxBitpool: 35,
	}
	if got != want {
		t.Errorf("chose %+v, want %+v", got, want)
	}
}

func TestChoosingWithNothingInCommon(t *testing.T) {
	mono := SinkSBC()
	mono.Channels = ChannelMono
	if _, err := Choose(mono, SourceSBC()); err == nil {
		t.Error("a mono-only sink was given a configuration")
	}

	narrow := SinkSBC()
	narrow.MinBitpool, narrow.MaxBitpool = 60, 64
	if _, err := Choose(narrow, SourceSBC()); err == nil {
		t.Error("bitpools that do not overlap were accepted")
	}
}

func TestLabelsWrapAtSixteen(t *testing.T) {
	var c Client
	var last Message
	for range 17 {
		last = c.Ask(SignalDiscover)
	}
	if last.Label != 1 {
		t.Errorf("the seventeenth command has label %d", last.Label)
	}
	if !c.Answers(last.Accept()) || c.Answers(last) {
		t.Error("an answer was not matched to its command")
	}
}

func TestTheSourceEndpointOffersWhatItEncodes(t *testing.T) {
	s := NewSourceServer(1)
	seps, err := ParseSEPs(s.Handle(Message{Signal: SignalDiscover}).Data)
	if err != nil || len(seps) != 1 || seps[0].TSEP != Source {
		t.Fatalf("discovered %+v, %v", seps, err)
	}

	caps, err := ParseCapabilities(s.Handle(Message{Signal: SignalGetCapabilities,
		Data: []byte{AddressTo(1)}}).Data)
	if err != nil {
		t.Fatal(err)
	}
	codec, _ := Find(caps, CatMediaCodec)
	if got, _ := ParseSBC(codec); got != SourceSBC() {
		t.Errorf("offered %+v", got)
	}
}
