package codec

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/gen2brain/aac"
	gomp3 "github.com/hajimehoshi/go-mp3"
	"github.com/mewkiz/flac"

	"github.com/ygelfand/libcountertop/pkg/audio/stereo"
)

const readFrames = 4096

type Decoder interface {
	Rate() int
	Next() ([]int16, error)
}

type PCM16 struct {
	R        io.Reader
	Channels int
	Hz       int
	buf      []byte
	held     int
}

func (d *PCM16) Rate() int { return d.Hz }

func (d *PCM16) Next() ([]int16, error) {
	channels := max(d.Channels, 1)
	frame := 2 * channels
	if d.buf == nil {
		d.buf = make([]byte, readFrames*frame)
	}
	n, err := d.R.Read(d.buf[d.held:])
	n += d.held
	whole := n - n%frame
	out := fold16(d.buf[:whole], channels)
	d.held = copy(d.buf, d.buf[whole:n])
	if len(out) > 0 {
		return out, nil
	}
	if err == nil {
		return nil, nil
	}
	return nil, err
}

func fold16(b []byte, channels int) []int16 {
	switch channels {
	case 1:
		out := make([]int16, len(b))
		for i := range len(b) / 2 {
			v := int16(binary.LittleEndian.Uint16(b[2*i:]))
			out[2*i], out[2*i+1] = v, v
		}
		return out
	case 2:
		out := make([]int16, len(b)/2)
		for i := range out {
			out[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
		}
		return out
	}
	samples := make([]float32, len(b)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	return stereo.Fold(samples, stereo.Wave(channels))
}

func MP3Stream(r io.Reader) (Decoder, error) {
	d, err := gomp3.NewDecoder(r)
	if err != nil {
		return nil, fmt.Errorf("mp3: %w", err)
	}
	return &PCM16{R: d, Channels: 2, Hz: d.SampleRate()}, nil
}

type flacStream struct {
	s     *flac.Stream
	shift int
	scale float32
}

func FLACStream(r io.Reader) (Decoder, error) {
	s, err := flac.New(r)
	if err != nil {
		return nil, fmt.Errorf("flac: %w", err)
	}
	return &flacStream{
		s:     s,
		shift: int(s.Info.BitsPerSample) - 16,
		scale: 1 / float32(int64(1)<<(s.Info.BitsPerSample-1)),
	}, nil
}

func (d *flacStream) Rate() int { return int(d.s.Info.SampleRate) }

func (d *flacStream) Next() ([]int16, error) {
	f, err := d.s.ParseNext()
	if err != nil {
		return nil, err
	}
	n, channels := int(f.BlockSize), len(f.Subframes)
	if channels <= 2 {
		out := make([]int16, 2*n)
		right := channels - 1
		for i := range n {
			out[2*i] = d.to16(f.Subframes[0].Samples[i])
			out[2*i+1] = d.to16(f.Subframes[right].Samples[i])
		}
		return out, nil
	}
	samples := make([]float32, n*channels)
	for c, sub := range f.Subframes {
		for i := range n {
			samples[i*channels+c] = float32(sub.Samples[i]) * d.scale
		}
	}
	return stereo.Fold(samples, stereo.Wave(channels)), nil
}

func (d *flacStream) to16(v int32) int16 {
	switch {
	case d.shift > 0:
		return int16(v >> d.shift)
	case d.shift < 0:
		return int16(v << -d.shift)
	}
	return int16(v)
}

type adtsStream struct {
	r   *aac.Reader
	buf []float32
}

func ADTSStream(r io.Reader) (Decoder, error) {
	d, err := aac.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("aac: %w", err)
	}
	return &adtsStream{r: d}, nil
}

func (a *adtsStream) Rate() int { return aacRate(a.r.Config()) }

func (a *adtsStream) Next() ([]int16, error) {
	channels := max(a.r.Config().Channels, 1)
	if a.buf == nil {
		a.buf = make([]float32, readFrames*channels)
	}
	n, err := a.r.Read(a.buf[:len(a.buf)-len(a.buf)%channels])
	out := stereo.Fold(a.buf[:n-n%channels], stereo.Wave(channels))
	if len(out) > 0 {
		return out, nil
	}
	return nil, err
}
