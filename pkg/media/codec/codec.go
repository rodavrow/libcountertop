// Package codec turns compressed sound into the stereo 16-bit samples the speaker plays, for every source.
package codec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/gen2brain/aac"
	"github.com/gravity-zero/ac3go/ac3"
	ac3pcm "github.com/gravity-zero/ac3go/pcm"
	"github.com/jfreymuth/vorbis"
	"github.com/pion/opus"

	"github.com/ygelfand/libcountertop/pkg/audio/stereo"
)

const (
	Opus   = "A_OPUS"
	AAC    = "A_AAC"
	MP3    = "A_MPEG/L3"
	FLAC   = "A_FLAC"
	Vorbis = "A_VORBIS"
	AC3    = "A_AC3"
	EAC3   = "A_EAC3"

	opusRate  = 48000
	opusFrame = 5760
	pipedHeld = 64

	aacMain = 1
	aacLC   = 2
)

var ErrUnplayable = errors.New("not a format this plays")

var dolbySync = []byte{0x0b, 0x77}

type Sound struct {
	decode func(data []byte) ([]int16, error)
	rate   func() int
}

func (s *Sound) Decode(data []byte) ([]int16, error) { return s.decode(data) }

func (s *Sound) Rate() int { return s.rate() }

func fixed(rate int) func() int { return func() int { return rate } }

func Audio(ctx context.Context, name string, private []byte, rate int) (*Sound, error) {
	switch name {
	case Opus:
		return opusSound()
	case AAC:
		return aacSound(private)
	case Vorbis:
		return vorbisSound(private)
	case MP3:
		return &Sound{decode: piped(ctx, nil, MP3Stream), rate: fixed(rate)}, nil
	case FLAC:
		return &Sound{decode: piped(ctx, private, FLACStream), rate: fixed(rate)}, nil
	case AC3, EAC3:
		return dolbySound(rate)
	}
	return nil, fmt.Errorf("%w: sound %s", ErrUnplayable, name)
}

func opusSound() (*Sound, error) {
	dec, err := opus.NewDecoderWithOutput(opusRate, 2)
	if err != nil {
		return nil, fmt.Errorf("opus: %w", err)
	}
	buf := make([]int16, opusFrame*2)
	return &Sound{decode: func(data []byte) ([]int16, error) {
		got, err := dec.DecodeToInt16(data, buf)
		if err != nil {
			return nil, err
		}
		return append([]int16(nil), buf[:got*2]...), nil
	}, rate: fixed(opusRate)}, nil
}

func aacSound(config []byte) (*Sound, error) {
	cfg, err := aac.ParseConfig(config)
	if err != nil {
		return nil, fmt.Errorf("aac: %w", err)
	}
	if cfg.ObjectType == aacMain {
		cfg.ObjectType = aacLC
	}
	dec, err := aac.NewDecoder(cfg)
	if err != nil {
		if errors.Is(err, aac.ErrUnsupported) {
			return nil, fmt.Errorf(
				"%w: AAC object type %d, %d channels",
				ErrUnplayable,
				cfg.ObjectType,
				cfg.Channels,
			)
		}
		return nil, fmt.Errorf("aac: %w", err)
	}
	var buf []float32
	return &Sound{decode: func(data []byte) ([]int16, error) {
		out, err := dec.Decode(buf[:0], data)
		if err != nil {
			return nil, err
		}
		buf = out
		return stereo.Fold(out, stereo.Wave(dec.Config().Channels)), nil
	}, rate: func() int { return aacRate(dec.Config()) }}, nil
}

func aacRate(c aac.Config) int {
	if c.SBR && c.ExtSampleRate > 0 {
		return c.ExtSampleRate
	}
	return c.SampleRate
}

func dolbySound(rate int) (*Sound, error) {
	dec := ac3.NewDecoder()
	if err := dec.SetDownmix(ac3pcm.LayoutStereo); err != nil {
		return nil, err
	}
	var frame []float32
	var split []byte
	return &Sound{decode: func(data []byte) ([]int16, error) {
		if len(split) > 0 {
			data, split = append(split, data...), nil
		}
		var out []int16
		for len(data) > 0 {
			if err := dec.DecodeFrame(data); err != nil {
				if errors.Is(err, ac3.ErrShortFrame) && len(data) < dec.Header().Sync.FrameSize {
					split = bytes.Clone(data)
					return out, nil
				}
				if errors.Is(err, ac3.ErrNoSync) {
					next := bytes.Index(data[1:], dolbySync)
					if next < 0 {
						if data[len(data)-1] == dolbySync[0] {
							split = []byte{dolbySync[0]}
						}
						return out, nil
					}
					data = data[1+next:]
					continue
				}
				if errors.Is(err, ac3.ErrUnsupportedBSID) {
					err = fmt.Errorf("%w: %w", ErrUnplayable, err)
				}
				return out, err
			}
			layout := dec.OutputLayout()
			planes := make([][]float32, len(layout))
			for c := range planes {
				planes[c] = dec.Samples(c)
			}
			frame = interleave(frame[:0], planes)
			out = append(out, stereo.Fold(frame, speakers(layout))...)
			n := dec.AccessUnitSize()
			if n <= 0 || n > len(data) {
				break
			}
			data = data[n:]
		}
		return out, nil
	}, rate: func() int {
		if r := dec.Header().Sync.SampleRate; r > 0 {
			return r
		}
		return rate
	}}, nil
}

func interleave(dst []float32, planes [][]float32) []float32 {
	if len(planes) == 0 {
		return dst
	}
	for i := range planes[0] {
		for _, p := range planes {
			dst = append(dst, p[i])
		}
	}
	return dst
}

func speakers(l ac3pcm.Layout) stereo.Layout {
	out := make(stereo.Layout, len(l))
	for i, c := range l {
		switch c {
		case ac3pcm.ChannelLeft:
			out[i] = stereo.Left
		case ac3pcm.ChannelRight:
			out[i] = stereo.Right
		case ac3pcm.ChannelCenter:
			out[i] = stereo.Center
		case ac3pcm.ChannelLFE:
			out[i] = stereo.LFE
		case ac3pcm.ChannelLeftSurround, ac3pcm.ChannelBackLeft:
			out[i] = stereo.LeftSurround
		case ac3pcm.ChannelRightSurround, ac3pcm.ChannelBackRight:
			out[i] = stereo.RightSurround
		case ac3pcm.ChannelSideLeft:
			out[i] = stereo.LeftSide
		case ac3pcm.ChannelSideRight:
			out[i] = stereo.RightSide
		case ac3pcm.ChannelMonoSurround:
			out[i] = stereo.BackCenter
		}
	}
	return out
}

func vorbisSound(private []byte) (*Sound, error) {
	headers, err := xiphPackets(private)
	if err != nil {
		return nil, err
	}
	var dec vorbis.Decoder
	for _, h := range headers {
		if err := dec.ReadHeader(h); err != nil {
			return nil, fmt.Errorf("vorbis: %w", err)
		}
	}
	layout := stereo.Vorbis(dec.Channels())
	return &Sound{decode: func(data []byte) ([]int16, error) {
		samples, err := dec.Decode(data)
		if err != nil {
			return nil, err
		}
		return stereo.Fold(samples, layout), nil
	}, rate: fixed(dec.SampleRate())}, nil
}

func xiphPackets(b []byte) ([][]byte, error) {
	if len(b) < 1 {
		return nil, errors.New("vorbis: no setup headers")
	}
	count, b := int(b[0])+1, b[1:]
	sizes := make([]int, count-1)
	for i := range sizes {
		for {
			if len(b) == 0 {
				return nil, errors.New("vorbis: setup headers cut short")
			}
			sizes[i] += int(b[0])
			last := b[0] < 255
			b = b[1:]
			if last {
				break
			}
		}
	}
	out := make([][]byte, 0, count)
	for _, n := range sizes {
		if n > len(b) {
			return nil, errors.New("vorbis: setup headers cut short")
		}
		out = append(out, b[:n])
		b = b[n:]
	}
	return append(out, b), nil
}

func piped(
	ctx context.Context,
	prefix []byte,
	open func(io.Reader) (Decoder, error),
) func([]byte) ([]int16, error) {
	pr, pw := io.Pipe()
	out := make(chan []int16, pipedHeld)
	context.AfterFunc(ctx, func() { _ = pw.Close() })
	go func() {
		defer close(out)
		dec, err := open(pr)
		if err != nil {
			_ = pr.CloseWithError(err)
			return
		}
		for {
			pcm, err := dec.Next()
			if err != nil {
				_ = pr.CloseWithError(err)
				return
			}
			if len(pcm) == 0 {
				continue
			}
			select {
			case out <- pcm:
			case <-ctx.Done():
				return
			}
		}
	}()
	started := false
	return func(data []byte) ([]int16, error) {
		if !started && len(prefix) > 0 {
			if _, err := pw.Write(prefix); err != nil {
				return nil, err
			}
		}
		started = true
		if _, err := pw.Write(data); err != nil {
			return nil, err
		}
		var pcm []int16
		for {
			select {
			case p, ok := <-out:
				if !ok {
					return pcm, nil
				}
				pcm = append(pcm, p...)
			default:
				return pcm, nil
			}
		}
	}
}
