package codec

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"testing"
)

func loud(pcm []int16) float64 {
	var sum float64
	for _, s := range pcm {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(max(len(pcm), 1)))
}

func TestDolbyDecodesToStereo(t *testing.T) {
	data, err := os.ReadFile("testdata/tone-5.1.ac3")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{AC3, EAC3} {
		s, err := Audio(context.Background(), name, nil, 48000)
		if err != nil {
			t.Fatal(err)
		}
		pcm, err := s.Decode(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s.Rate() != 48000 {
			t.Errorf("%s rate %d", name, s.Rate())
		}
		if len(pcm) != 2*7*1536 {
			t.Fatalf(
				"%s: %d samples, want all seven syncframes of the packet as stereo",
				name,
				len(pcm),
			)
		}
		if rms := loud(pcm); rms < 1000 {
			t.Errorf("%s: rms %.0f, want the tone", name, rms)
		}
	}
}

func TestDolbySplitAcrossPacketsDecodesWhole(t *testing.T) {
	data, err := os.ReadFile("testdata/tone-5.1.ac3")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Audio(context.Background(), AC3, nil, 48000)
	if err != nil {
		t.Fatal(err)
	}
	var pcm []int16
	for len(data) > 0 {
		n := min(1000, len(data))
		out, err := s.Decode(data[:n])
		if err != nil {
			t.Fatal(err)
		}
		pcm = append(pcm, out...)
		data = data[n:]
	}
	if len(pcm) != 2*7*1536 {
		t.Errorf("%d samples from 1000-byte pieces, want all seven syncframes as stereo", len(pcm))
	}
}

func TestDolbyJoinedPartWayFindsTheNextSyncframe(t *testing.T) {
	data, err := os.ReadFile("testdata/tone-5.1.ac3")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Audio(context.Background(), AC3, nil, 48000)
	if err != nil {
		t.Fatal(err)
	}
	var pcm []int16
	for rest := data[500:]; len(rest) > 0; {
		n := min(700, len(rest))
		out, err := s.Decode(rest[:n])
		if err != nil {
			t.Fatal(err)
		}
		pcm = append(pcm, out...)
		rest = rest[n:]
	}
	if len(pcm) != 2*6*1536 {
		t.Errorf(
			"%d samples joined 500 bytes in, want the six whole syncframes after the cut as stereo",
			len(pcm),
		)
	}
}

func TestAACLabelledMainDecodesAsLC(t *testing.T) {
	data, err := os.ReadFile("testdata/tone-lc.aac")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Audio(context.Background(), AAC, []byte{0x09, 0x90}, 48000)
	if err != nil {
		t.Fatalf("an AAC stream labelled Main: %v", err)
	}
	var pcm []int16
	for len(data) >= 7 {
		n := int(data[3]&3)<<11 | int(data[4])<<3 | int(data[5]>>5)
		if n < 7 || n > len(data) {
			break
		}
		out, err := s.Decode(data[7:n])
		if err != nil {
			t.Fatal(err)
		}
		pcm = append(pcm, out...)
		data = data[n:]
	}
	if rms := loud(pcm); len(pcm) < 48000 || rms < 1000 {
		t.Errorf("%d samples at rms %.0f, want the second of tone", len(pcm), rms)
	}
}

func TestUnknownSoundIsUnplayable(t *testing.T) {
	if _, err := Audio(context.Background(), "A_DTS", nil, 48000); !errors.Is(err, ErrUnplayable) {
		t.Errorf("err %v, want ErrUnplayable", err)
	}
}

func TestPCMFoldsFiveOneToStereo(t *testing.T) {
	var b bytes.Buffer
	for range 4 {
		for c := range 6 {
			v := int16(0)
			if c == 2 {
				v = 16384
			}
			_ = binary.Write(&b, binary.LittleEndian, v)
		}
	}
	d := &PCM16{R: &b, Channels: 6, Hz: 48000}
	pcm, err := d.Next()
	if err != nil {
		t.Fatal(err)
	}
	if len(pcm) != 8 || pcm[0] == 0 || pcm[0] != pcm[1] {
		t.Errorf("center-only 5.1 gave %v, want equal non-zero left and right", pcm)
	}
}
