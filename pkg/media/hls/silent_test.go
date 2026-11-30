package hls

import (
	"bytes"
	"testing"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	tscodecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts/codecs"
)

func TestASegmentWhoseSoundHasNotStartedIsPassedOver(t *testing.T) {
	var buf bytes.Buffer
	picture := &mpegts.Track{Codec: &tscodecs.H264{}}
	sound := &mpegts.Track{Codec: &tscodecs.MPEG4Audio{Config: mpeg4audio.AudioSpecificConfig{
		Type: mpeg4audio.ObjectTypeAACLC, SampleRate: 48000, ChannelConfig: 2,
	}}}
	w := &mpegts.Writer{W: &buf, Tracks: []*mpegts.Track{picture, sound}}
	if err := w.Initialize(); err != nil {
		t.Fatal(err)
	}
	key := [][]byte{{0x67, 0x4d, 0x40, 0x1f}, {0x68, 0xee, 0x3c, 0x80}, {0x65, 0x88}}
	if err := w.WriteH264(picture, 0, 0, key); err != nil {
		t.Fatal(err)
	}
	s := &Stream{}
	if err := s.transport(buf.Bytes(), true, true); err != nil {
		t.Fatalf("err = %v, want the segment passed over", err)
	}
}
