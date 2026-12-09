package rtc

import (
	"math"
	"testing"

	"github.com/pion/opus"
)

// voice encodes 20 ms frames of one continuous 16 kHz tone, as loud as each call asks.
func voice(t *testing.T) func(amplitude float64) []byte {
	t.Helper()
	enc, err := opus.NewEncoder(opus.WithChannels(1), opus.WithApplication(opus.ApplicationVoIP))
	if err != nil {
		t.Fatal(err)
	}
	phase := 0.0
	out := make([]byte, 1275)
	return func(amplitude float64) []byte {
		pcm := make([]int16, FrameSamples)
		for i := range pcm {
			pcm[i] = int16(amplitude * math.Sin(phase))
			phase += 2 * math.Pi * 180 / 16000
		}
		n, err := enc.EncodeSILK(pcm, opus.BandwidthWideband, out)
		if err != nil {
			t.Fatal(err)
		}
		return append([]byte(nil), out[:n]...)
	}
}

func loudest(pcm []int16) int {
	top := 0
	for _, v := range pcm {
		top = max(top, int(v), -int(v))
	}
	return top
}

// quiet is well under what a listener takes for speech.
const quiet = 100

// A reply stopped mid-word leaves the decoder holding loud speech. The silence the stream sends
// when it is listened to again must not come out as a burst of that speech: the avatar takes it
// for the next reply's first sound and gives the reply up as silent.
func TestRegressionSilenceAfterSkippedPacketsDecodesSilent(t *testing.T) {
	frame := voice(t)
	ear, err := newOpusEar()
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		pcm, err := ear.hear(frame(12000))
		if err != nil {
			t.Fatal(err)
		}
		if len(pcm) != PlayRate/50*PlayChannels {
			t.Fatalf("decoded %d samples, want 20 ms", len(pcm))
		}
	}
	for range 100 {
		frame(0)
		ear.skip()
	}

	for i := range 5 {
		pcm, err := ear.hear(frame(0))
		if err != nil {
			t.Fatal(err)
		}
		if got := loudest(pcm); got > quiet {
			t.Fatalf("silent packet %d after the skipped ones peaks at %d, want under %d",
				i, got, quiet)
		}
	}
}

func TestSpeechIsDecodedLoud(t *testing.T) {
	frame := voice(t)
	ear, err := newOpusEar()
	if err != nil {
		t.Fatal(err)
	}
	var pcm []int16
	for range 10 {
		if pcm, err = ear.hear(frame(12000)); err != nil {
			t.Fatal(err)
		}
	}
	if got := loudest(pcm); got < 6000 {
		t.Fatalf("speech peaks at %d, want it loud", got)
	}
}

// Speech picked up again after skipped packets is heard at once, not lost to the fresh start.
func TestSpeechAfterSkippedPacketsIsHeard(t *testing.T) {
	frame := voice(t)
	ear, err := newOpusEar()
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := ear.hear(frame(12000)); err != nil {
			t.Fatal(err)
		}
	}
	for range 20 {
		frame(12000)
		ear.skip()
	}
	var top int
	for range 5 {
		pcm, err := ear.hear(frame(12000))
		if err != nil {
			t.Fatal(err)
		}
		top = max(top, loudest(pcm))
	}
	if top < 6000 {
		t.Fatalf("speech after the skipped packets peaks at %d, want it loud", top)
	}
}

// A packet lost while packets are skipped has nothing to be filled in from but old speech.
func TestRegressionALostPacketAmongSkippedOnesIsNotFilledIn(t *testing.T) {
	frame := voice(t)
	ear, err := newOpusEar()
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if _, err := ear.hear(frame(12000)); err != nil {
			t.Fatal(err)
		}
	}
	if pcm := ear.conceal(); loudest(pcm) < quiet {
		t.Fatalf("a packet lost mid-speech was filled in with a peak of %d, want speech",
			loudest(pcm))
	}
	ear.skip()

	if pcm := ear.conceal(); pcm != nil {
		t.Fatalf("filled in a lost packet with a peak of %d after skipping", loudest(pcm))
	}
}
