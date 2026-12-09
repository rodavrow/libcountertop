package sbc

import (
	"fmt"
	"math/bits"
	"slices"
)

type bitWriter struct {
	buf []byte
	at  int
}

func (w *bitWriter) write(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		if v>>uint(i)&1 != 0 {
			w.buf[w.at>>3] |= 0x80 >> (w.at & 7)
		}
		w.at++
	}
}

type Encoder struct {
	Header Header

	filters [2]analysis
}

func NewEncoder(h Header) (*Encoder, error) {
	if h.Subbands != 8 {
		return nil, fmt.Errorf("sbc: encoding %d subbands, only 8 are", h.Subbands)
	}
	if h.Blocks%4 != 0 || h.Blocks < 4 || h.Blocks > 16 {
		return nil, fmt.Errorf("sbc: %d blocks", h.Blocks)
	}
	if h.Bitpool < 2 || h.Bitpool > h.maxBitpool() {
		return nil, fmt.Errorf("sbc: bitpool %d", h.Bitpool)
	}
	if !slices.Contains(rates[:], h.Rate) {
		return nil, fmt.Errorf("sbc: %d Hz", h.Rate)
	}
	return &Encoder{Header: h}, nil
}

// Interleaved PCM in, Blocks*Subbands samples per channel.
func (e *Encoder) Encode(pcm []int16) ([]byte, error) {
	h := e.Header
	channels := h.Channels()
	if len(pcm) != h.Samples()*channels {
		return nil, fmt.Errorf("sbc: %d samples for a frame of %d", len(pcm), h.Samples()*channels)
	}

	var sb [2][]int
	block := make([]int16, h.Subbands)
	for ch := range channels {
		sb[ch] = make([]int, h.Samples())
		for blk := range h.Blocks {
			for i := range h.Subbands {
				block[i] = pcm[(blk*h.Subbands+i)*channels+ch]
			}
			e.filters[ch].block(block, sb[ch][blk*h.Subbands:])
		}
	}

	scale := make([]int, channels*h.Subbands)
	var join uint32
	if h.Joint() {
		join = e.jointScale(sb, scale)
	} else {
		for ch := range channels {
			for s := range h.Subbands {
				scale[ch*h.Subbands+s] = scaleOf(sb[ch], s, h)
			}
		}
	}

	nbits := Allocate(h, scale)

	for s := range h.Subbands {
		if join&(1<<s) == 0 {
			continue
		}
		for blk := range h.Blocks {
			i := blk*h.Subbands + s
			l, r := sb[0][i], sb[1][i]
			sb[0][i], sb[1][i] = (l+r)>>1, (l-r)>>1
		}
	}

	frame := make([]byte, h.Length())
	frame[0] = Syncword
	frame[1] = byte(rateIndex(h.Rate)<<6 | (h.Blocks/4-1)<<4 | h.Mode<<2 |
		h.Allocation<<1 | (h.Subbands/4 - 1))
	frame[2] = byte(h.Bitpool)

	w := &bitWriter{buf: frame, at: headerBytes * 8}
	if h.Joint() {
		for s := range h.Subbands {
			w.write(join>>uint(s)&1, 1)
		}
	}
	for _, sf := range scale {
		w.write(uint32(sf), 4)
	}

	for blk := range h.Blocks {
		for ch := range channels {
			for s := range h.Subbands {
				n := nbits[ch][s]
				if n == 0 {
					continue
				}
				levels := 1<<n - 1
				v := sb[ch][blk*h.Subbands+s]
				sf := scale[ch*h.Subbands+s]
				w.write(uint32(((v*levels)>>(sf+1)+levels)>>1), n)
			}
		}
	}

	crc, err := CRC(h, frame)
	if err != nil {
		return nil, err
	}
	frame[3] = crc
	return frame, nil
}

func magnitude(v int) uint32 {
	if v < 0 {
		return uint32(^v)
	}
	return uint32(v)
}

func highest(m uint32) int {
	if m == 0 {
		return 0
	}
	return bits.Len32(m) - 1
}

func scaleOf(samples []int, s int, h Header) int {
	var m uint32
	for blk := range h.Blocks {
		m |= magnitude(samples[blk*h.Subbands+s])
	}
	return highest(m)
}

func (e *Encoder) jointScale(sb [2][]int, scale []int) uint32 {
	h := e.Header
	var join uint32
	for s := range h.Subbands {
		var m, mj [2]uint32
		for blk := range h.Blocks {
			i := blk*h.Subbands + s
			l, r := sb[0][i], sb[1][i]
			m[0] |= magnitude(l)
			m[1] |= magnitude(r)
			mj[0] |= magnitude(l + r)
			mj[1] |= magnitude(l - r)
		}
		left, right := highest(m[0]), highest(m[1])
		sum, diff := highest(mj[0]), highest(mj[1])
		if s < h.Subbands-1 && sum+diff < left+right {
			join |= 1 << s
			left, right = sum, diff
		}
		scale[s], scale[h.Subbands+s] = left, right
	}
	return join
}
