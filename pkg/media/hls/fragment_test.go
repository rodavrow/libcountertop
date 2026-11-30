package hls

import (
	"testing"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
	mp4codecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mp4/codecs"
)

func TestFragmentSamplesInterleaveByTime(t *testing.T) {
	in := &fmp4Init{
		init: &fmp4.Init{Tracks: []*fmp4.InitTrack{
			{ID: 1, TimeScale: 90000, Codec: &mp4codecs.H264{}},
			{ID: 2, TimeScale: 48000, Codec: &mp4codecs.MPEG4Audio{
				Config: mpeg4audio.AudioSpecificConfig{
					Type:          mpeg4audio.ObjectTypeAACLC,
					SampleRate:    48000,
					ChannelConfig: 2,
				},
			}},
		}},
		trex: map[int]uint32{2: 1024},
	}
	video := &fmp4.PartTrack{ID: 1, BaseTime: 0}
	for range 4 {
		video.Samples = append(
			video.Samples,
			&fmp4.Sample{Duration: 3000, PTSOffset: 6000, Payload: []byte{1}},
		)
	}
	audio := &fmp4.PartTrack{ID: 2, BaseTime: 0}
	for range 3 {
		audio.Samples = append(audio.Samples, &fmp4.Sample{Payload: []byte{2}})
	}
	samples, pictured := fragmentSamples(fmp4.Parts{{Tracks: []*fmp4.PartTrack{video, audio}}}, in)
	if !pictured {
		t.Fatal("no picture track found")
	}
	type want struct {
		picture bool
		decode  time.Duration
		at      time.Duration
	}
	ms := func(n float64) time.Duration { return time.Duration(n * float64(time.Millisecond)) }
	wants := []want{
		{true, 0, ms(66.666666)},
		{false, 0, 0},
		{false, ms(21.333333), ms(21.333333)},
		{true, ms(33.333333), ms(100)},
		{false, ms(42.666666), ms(42.666666)},
		{true, ms(66.666666), ms(133.333333)},
		{true, ms(100), ms(166.666666)},
	}
	if len(samples) != len(wants) {
		t.Fatalf("got %d samples, want %d", len(samples), len(wants))
	}
	near := func(a, b time.Duration) bool { return (a - b).Abs() < time.Microsecond }
	for i, w := range wants {
		g := samples[i]
		if g.picture != w.picture || !near(g.decode, w.decode) || !near(g.at, w.at) {
			t.Errorf("sample %d = picture %v decode %v at %v, want picture %v decode %v at %v",
				i, g.picture, g.decode, g.at, w.picture, w.decode, w.at)
		}
	}
	if samples[1].config.SampleRate != 48000 {
		t.Errorf("audio sample config %+v", samples[1].config)
	}
}
