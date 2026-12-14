package sendspin

import (
	"bytes"
	"encoding/binary"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

const (
	chunkBlock   = 960 // the reference server's block size: 20 ms at 48 kHz, one frame to a chunk
	streamBlocks = 100
)

// Mirrors sendspin-go's encode.FLACEncoder; that package binds libopus through cgo.
func encodedStream(t *testing.T, block, blocks int) (header []byte, chunks [][]byte, want []int16) {
	t.Helper()

	buf := &bytes.Buffer{}
	enc, err := flac.NewEncoder(buf, &meta.StreamInfo{
		BlockSizeMin:  uint16(block),
		BlockSizeMax:  uint16(block),
		SampleRate:    Rate,
		NChannels:     Channels,
		BitsPerSample: Bits,
	})
	if err != nil {
		t.Fatalf("flac.NewEncoder: %v", err)
	}
	defer enc.Close()
	enc.EnablePredictionAnalysis(true)

	header = append(header, buf.Bytes()...)
	buf.Reset()

	for b := range blocks {
		subs := make([]*frame.Subframe, Channels)
		for c := range subs {
			subs[c] = &frame.Subframe{
				SubHeader: frame.SubHeader{Pred: frame.PredVerbatim},
				Samples:   make([]int32, block),
				NSamples:  block,
			}
		}
		for i := range block {
			for c := range Channels {
				v := int32(((b*block+i)*37)%3001 - 1500 + c*7)
				subs[c].Samples[i] = v
				want = append(want, int16(v))
			}
		}

		if err := enc.WriteFrame(&frame.Frame{
			Header: frame.Header{
				HasFixedBlockSize: true,
				BlockSize:         uint16(block),
				SampleRate:        Rate,
				Channels:          frame.ChannelsLR,
				BitsPerSample:     Bits,
				Num:               uint64(b),
			},
			Subframes: subs,
		}); err != nil {
			t.Fatalf("encoding block %d: %v", b, err)
		}

		chunks = append(chunks, bytes.Clone(buf.Bytes()))
		buf.Reset()
	}
	return header, chunks, want
}

func blockAt(t *testing.T, want []int16, block int) map[[2]int16]int {
	t.Helper()

	at := make(map[[2]int16]int, streamBlocks)
	for b := range streamBlocks {
		i := b * block * Channels
		key := [2]int16{want[i], want[i+1]}
		if _, seen := at[key]; seen {
			t.Fatalf("two blocks start with %v, so a frame cannot be traced to one", key)
		}
		at[key] = b
	}
	return at
}

func lagged(t *testing.T, block int) (lags map[int]int, empty int) {
	t.Helper()

	header, chunks, want := encodedStream(t, block, streamBlocks)
	from := blockAt(t, want, block)

	d, err := newFLACDecoder(header)
	if err != nil {
		t.Fatalf("newFLACDecoder: %v", err)
	}
	defer d.close()

	lags = map[int]int{}
	for i, chunk := range chunks {
		pcm, err := d.decode(chunk)
		if err != nil {
			t.Fatalf("decoding chunk %d: %v", i, err)
		}
		if len(pcm) == 0 {
			empty++
			continue
		}

		b, ok := from[[2]int16{pcm[0], pcm[1]}]
		if !ok {
			t.Fatalf("chunk %d returned a frame from no block", i)
		}
		lags[i-b]++
	}
	return lags, empty
}

func TestFLACLagDoesNotVary(t *testing.T) {
	for _, block := range []int{480, 960, 1152, 2048, 4096} {
		lags, empty := lagged(t, block)
		t.Logf("block %d: %d decoded to nothing, lag %v", block, empty, lags)

		if len(lags) != 1 {
			t.Errorf("block %d: lag varies: %v, each step worth %d ms", block, lags,
				block*1000/Rate)
		}
	}
}

func TestFLACPlaysTheFrameTheChunkCarried(t *testing.T) {
	header, chunks, want := encodedStream(t, chunkBlock, streamBlocks)

	d, err := newFLACDecoder(header)
	if err != nil {
		t.Fatalf("newFLACDecoder: %v", err)
	}
	defer d.close()

	o := playing(t)
	for i, chunk := range chunks {
		pcm, err := d.decode(chunk)
		if err != nil {
			t.Fatalf("decoding chunk %d: %v", i, err)
		}
		if len(pcm) > 0 {
			o.Write(microsFor(int64(i*chunkBlock)), pcm)
		}
	}

	played := streamBlocks * chunkBlock
	got := rendered(o, 1000, played)

	if at := firstWrong(got, want[:played*Channels]); at >= 0 {
		t.Errorf("output frame %d is %d, want %d", at/Channels, got[at], want[at])
	}
}

func TestFLACSurvivesALongStream(t *testing.T) {
	const total = 20000

	header, chunks, _ := encodedStream(t, chunkBlock, streamBlocks)

	d, err := newFLACDecoder(header)
	if err != nil {
		t.Fatalf("newFLACDecoder: %v", err)
	}
	defer d.close()

	var fed, back atomic.Int64
	done := make(chan struct{})

	go func() {
		defer close(done)
		for i := range total {
			pcm, err := d.decode(chunks[i%len(chunks)])
			fed.Add(1)
			if err != nil {
				t.Errorf("decoding chunk %d: %v", i, err)
				return
			}
			if len(pcm) > 0 {
				back.Add(1)
			}
		}
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()

	last, still := int64(-1), 0
	for {
		select {
		case <-done:
			if held := fed.Load() - back.Load(); held > 1 {
				t.Errorf("%d frames held after %d chunks, want the steady one", held, total)
			}
			return

		case <-tick.C:
			at := fed.Load()
			if at != last {
				last, still = at, 0
				continue
			}
			if still++; still < 15 {
				continue
			}

			stacks := make([]byte, 1<<16)
			stacks = stacks[:runtime.Stack(stacks, true)]
			t.Fatalf(
				"the decoder took no chunk for %ds, stopped at %d of %d holding %d frames\n\n%s",
				still,
				at,
				total,
				at-back.Load(),
				stacks,
			)
		}
	}
}

func TestPCMRendersWhatWasEncoded(t *testing.T) {
	_, _, want := encodedStream(t, chunkBlock, streamBlocks)

	d, err := newPCMDecoder(Bits)
	if err != nil {
		t.Fatalf("newPCMDecoder: %v", err)
	}

	o := playing(t)
	for b := range streamBlocks {
		chunk := make([]byte, chunkBlock*Channels*2)
		for i := range chunkBlock * Channels {
			binary.LittleEndian.PutUint16(chunk[i*2:], uint16(want[b*chunkBlock*Channels+i]))
		}

		pcm, err := d.decode(chunk)
		if err != nil {
			t.Fatalf("decoding chunk %d: %v", b, err)
		}
		o.Write(microsFor(int64(b*chunkBlock)), pcm)
	}

	got := rendered(o, 1000, streamBlocks*chunkBlock)
	if at := firstWrong(got, want); at >= 0 {
		t.Errorf("output frame %d is %d, want %d", at/Channels, got[at], want[at])
	}
}

type startSink struct{}

func (startSink) Attach(Renderer)          {}
func (startSink) FrameAt(time.Time) uint64 { return 1000 }

type unsyncedClock struct{}

func (unsyncedClock) Local(server int64) time.Time {
	return time.Unix(0, 0).Add(time.Duration(server) * time.Microsecond)
}
func (unsyncedClock) Now() int64   { return 0 }
func (unsyncedClock) Synced() bool { return false }

func playing(t *testing.T) *Output {
	t.Helper()
	o := NewOutput(startSink{})
	if err := o.Open(Rate, Channels, Bits); err != nil {
		t.Fatal(err)
	}
	o.Use(unsyncedClock{})
	return o
}

func microsFor(n int64) int64 { return n * 1e6 / Rate }

func rendered(o *Output, from uint64, n int) []int16 {
	buf := make([]int16, n*Channels)
	o.Render(from, buf)
	return buf
}

func firstWrong(got, want []int16) int {
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			return i
		}
	}
	return -1
}
