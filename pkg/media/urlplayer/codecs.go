package urlplayer

import (
	"context"
	"io"

	mediacodec "github.com/ygelfand/libcountertop/pkg/media/codec"
)

const (
	codecOpusName = mediacodec.Opus
	codecAACName  = mediacodec.AAC
	codecMP3Name  = mediacodec.MP3
	codecAC3Name  = mediacodec.AC3
	codecEAC3Name = mediacodec.EAC3
)

type frames func(data []byte) ([]int16, error)

func audioFrames(ctx context.Context, name string, private []byte, rate int) (frames, int, error) {
	s, err := mediacodec.Audio(ctx, name, private, rate)
	if err != nil {
		return nil, 0, err
	}
	return s.Decode, s.Rate(), nil
}

type streamed struct{ mediacodec.Decoder }

func (s streamed) rate() int { return s.Rate() }

func (s streamed) next() ([]int16, error) { return s.Next() }

func opened(open func(io.Reader) (mediacodec.Decoder, error), r io.Reader) (decoder, error) {
	d, err := open(r)
	if err != nil {
		return nil, err
	}
	return streamed{d}, nil
}
