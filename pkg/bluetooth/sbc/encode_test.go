package sbc

import (
	"math"
	"testing"
)

func tones(frames int, h Header) []int16 {
	n := frames * h.Samples()
	out := make([]int16, 0, n*h.Channels())
	for i := range n {
		t := float64(i) / float64(h.Rate)
		out = append(out, int16(12000*math.Sin(2*math.Pi*1000*t)))
		if h.Channels() == 2 {
			out = append(out, int16(9000*math.Sin(2*math.Pi*3100*t)))
		}
	}
	return out
}

func roundTrip(t *testing.T, h Header, frames int) (in, out []int16) {
	t.Helper()

	e, err := NewEncoder(h)
	if err != nil {
		t.Fatal(err)
	}
	in = tones(frames, h)
	step := h.Samples() * h.Channels()

	var f Filter
	for i := 0; i < len(in); i += step {
		frame, err := e.Encode(in[i : i+step])
		if err != nil {
			t.Fatal(err)
		}
		if len(frame) != h.Length() {
			t.Fatalf("a frame of %d bytes, want %d", len(frame), h.Length())
		}
		got, err := Unpack(frame)
		if err != nil {
			t.Fatalf("frame %d did not decode: %v", i/step, err)
		}
		pcm, err := f.Synthesize(got)
		if err != nil {
			t.Fatal(err)
		}
		for s := range pcm[0] {
			for ch := range pcm {
				out = append(out, pcm[ch][s])
			}
		}
	}
	return in, out
}

func snr(in, out []int16, channels, delay int) float64 {
	var signal, noise float64
	for i := 0; i+delay*channels < len(out) && i < len(in); i++ {
		if i < 2048*channels {
			continue
		}
		d := float64(out[i+delay*channels]) - float64(in[i])
		signal += float64(in[i]) * float64(in[i])
		noise += d * d
	}
	return 10 * math.Log10(signal/max(noise, 1))
}

func bestSNR(in, out []int16, channels int) (float64, int) {
	best, at := math.Inf(-1), 0
	for delay := range 200 {
		if v := snr(in, out, channels, delay); v > best {
			best, at = v, delay
		}
	}
	return best, at
}

func TestEncodedAudioDecodesBack(t *testing.T) {
	for _, h := range []Header{
		{Rate: 48000, Blocks: 16, Mode: JointStereo, Allocation: Loudness, Subbands: 8, Bitpool: 53},
		{Rate: 44100, Blocks: 16, Mode: Stereo, Allocation: Loudness, Subbands: 8, Bitpool: 53},
		{Rate: 48000, Blocks: 16, Mode: JointStereo, Allocation: SNR, Subbands: 8, Bitpool: 35},
		{Rate: 48000, Blocks: 8, Mode: Mono, Allocation: Loudness, Subbands: 8, Bitpool: 31},
		{Rate: 44100, Blocks: 12, Mode: DualChannel, Allocation: Loudness, Subbands: 8, Bitpool: 32},
	} {
		in, out := roundTrip(t, h, 200)
		got, delay := bestSNR(in, out, h.Channels())
		t.Logf("mode %d blocks %d bitpool %d: %.1f dB at a delay of %d", h.Mode, h.Blocks,
			h.Bitpool, got, delay)
		if got < 30 {
			t.Errorf("mode %d bitpool %d came back at %.1f dB", h.Mode, h.Bitpool, got)
		}
	}
}

func TestOnlyEightSubbandsEncode(t *testing.T) {
	if _, err := NewEncoder(Header{Rate: 48000, Blocks: 16, Mode: Stereo, Subbands: 4,
		Bitpool: 30}); err == nil {
		t.Error("four subbands were accepted")
	}
	if _, err := NewEncoder(Header{Rate: 22050, Blocks: 16, Mode: Stereo, Subbands: 8,
		Bitpool: 30}); err == nil {
		t.Error("22050 Hz was accepted")
	}
}

func TestEncodingTheWrongAmount(t *testing.T) {
	e, err := NewEncoder(Header{Rate: 48000, Blocks: 16, Mode: Stereo, Subbands: 8, Bitpool: 53})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Encode(make([]int16, 100)); err == nil {
		t.Error("100 samples made a frame")
	}
}
