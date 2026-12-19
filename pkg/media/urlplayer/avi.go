package urlplayer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/gen2brain/demux/avi"

	mediacodec "github.com/ygelfand/libcountertop/pkg/media/codec"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
)

var aviSound = map[uint16]string{
	0x0055: mediacodec.MP3,
	0x2000: mediacodec.AC3,
	0x00ff: mediacodec.AAC,
}

var aviPicture = map[string]uint32{
	"H264": playback.H264, "h264": playback.H264, "X264": playback.H264, "x264": playback.H264,
	"AVC1": playback.H264, "avc1": playback.H264, "DAVC": playback.H264,
	"HEVC": playback.HEVC, "hevc": playback.HEVC, "H265": playback.HEVC, "h265": playback.HEVC,
	"HVC1": playback.HEVC, "hvc1": playback.HEVC, "HEV1": playback.HEVC, "hev1": playback.HEVC,
	"XVID": playback.MPEG4, "xvid": playback.MPEG4, "DIVX": playback.MPEG4, "divx": playback.MPEG4,
	"DX50": playback.MPEG4, "dx50": playback.MPEG4, "FMP4": playback.MPEG4, "fmp4": playback.MPEG4,
	"MP4V": playback.MPEG4, "mp4v": playback.MPEG4,
}

func (t *track) openAVI(ctx context.Context, s stream) error {
	if s.ranged == nil {
		return fmt.Errorf("%w: an AVI from a server that refuses range requests", errUnplayable)
	}
	file, err := avi.Open(&mp4File{r: s.ranged}, s.size)
	if err != nil {
		return fmt.Errorf("urlplayer: avi: %w", err)
	}
	sound := file.Audio()
	if sound == nil || sound.Audio == nil {
		return fmt.Errorf("%w: an AVI without sound", errUnplayable)
	}
	name, ok := aviSound[sound.Audio.Tag]
	if !ok {
		return fmt.Errorf("%w: AVI sound with format tag %#04x", errUnplayable, sound.Audio.Tag)
	}
	var private []byte
	if name == mediacodec.AAC {
		private = sound.Audio.Extra
	}
	frame, hz, err := audioFrames(ctx, name, private, sound.Audio.SampleRate)
	if err != nil {
		return err
	}

	var pic *picture
	video := file.Video()
	if t.screen && video != nil && video.Video != nil {
		codec, ok := aviPicture[video.Video.Compression]
		if !ok {
			return fmt.Errorf("%w: AVI video %s", errUnplayable, video.Video.Compression)
		}
		var params [][]byte
		var extra h264.AnnexB
		switch {
		case codec == playback.MPEG4 && len(video.Video.Extra) == 0:
			params, err = mpeg4Headers(video)
			if err != nil {
				return err
			}
		case len(video.Video.Extra) == 0:
		case codec == playback.MPEG4:
			params = [][]byte{video.Video.Extra}
		case extra.Unmarshal(video.Video.Extra) == nil:
			params = extra
		}
		pic = newPicture(
			video.Video.Width,
			video.Video.Height,
			nalConfig{codec: codec, params: params},
		)
		t.picture = pic.playback()
	} else {
		video = nil
	}

	length := sound.Time(sound.Info(max(sound.Len()-1, 0)).Ticks)
	if video != nil && video.Len() > 0 {
		length = max(length, video.Time(video.Info(video.Len()-1).Ticks))
	}
	t.length.Store(int64(length))
	s.window(length)
	t.seekable = true
	return t.use(startMuxed(ctx, aviSamples(sound, video, t.at), frame, hz, t.at, pic))
}

func mpeg4Headers(video *avi.Stream) ([][]byte, error) {
	if video.Len() == 0 {
		return nil, nil
	}
	first, err := video.ReadSample(0, nil)
	if err != nil {
		return nil, fmt.Errorf("urlplayer: avi: the first video frame: %w", err)
	}
	if at := bytes.Index(first.Data, []byte{0, 0, 1, 0xb6}); at > 0 {
		return [][]byte{first.Data[:at]}, nil
	}
	return nil, nil
}

func aviSamples(sound, video *avi.Stream, at time.Duration) func() (sample, error) {
	si, vi := 0, 0
	if video != nil {
		for i := range video.Len() {
			when, key := video.SampleTime(i)
			if when > at {
				break
			}
			if key {
				vi = i
			}
		}
		if vi > 0 {
			at, _ = video.SampleTime(vi)
		}
	}
	for si < sound.Len() {
		if when, _ := sound.SampleTime(si); when >= at {
			break
		}
		si++
	}
	return func() (sample, error) {
		takeVideo := video != nil && vi < video.Len() &&
			(si >= sound.Len() || video.Info(vi).Offset < sound.Info(si).Offset)
		switch {
		case takeVideo:
			smp, err := video.ReadSample(vi, nil)
			vi++
			if err != nil {
				return sample{}, err
			}
			return sample{video: true, data: smp.Data, at: video.Time(smp.Ticks), key: smp.Key}, nil
		case si < sound.Len():
			smp, err := sound.ReadSample(si, nil)
			si++
			if err != nil {
				return sample{}, err
			}
			return sample{data: smp.Data, at: sound.Time(smp.Ticks)}, nil
		}
		return sample{}, io.EOF
	}
}
