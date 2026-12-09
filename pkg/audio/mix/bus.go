package mix

import (
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type Bus struct {
	mu    sync.Mutex
	lanes map[schema.Stream]*lane
	src   Source

	Ramp int

	srcBuf []int16
	parts  []Part
}

type Part struct {
	Stream  schema.Stream
	Samples []int16
	Level   float32
}

type lane struct {
	Queue
	gain     float32
	duck     float32
	ducked   float32
	muted    bool
	heard    time.Time
	times    int
	channels int
	fast     []int16

	pulled uint64
	marks  [kept]mark
	marked int
}

const kept = 256

type mark struct {
	at     uint64
	span   int
	before uint64
	got    int
}

func (l *lane) remember(m mark) {
	l.marks[l.marked%kept] = m
	l.marked++
}

func (l *lane) heardAt(frame uint64, channels int) uint64 {
	for i := range min(l.marked, kept) {
		m := l.marks[(l.marked-1-i)%kept]
		if frame < m.at {
			continue
		}
		into := (frame - m.at) * uint64(channels)
		if m.span == 0 || into >= uint64(m.span) {
			return m.before + uint64(m.got)
		}
		return m.before + uint64(m.got)*into/uint64(m.span)
	}
	if l.marked == 0 {
		return 0
	}
	return l.marks[(l.marked-min(l.marked, kept))%kept].before
}

func (l *lane) level() float32 {
	if l.muted {
		return 0
	}
	return l.gain
}

func advance(from, to float32, samples, ramp int) float32 {
	if samples <= 0 || from == to {
		return from
	}
	step := float32(samples)
	if ramp > 0 {
		step /= float32(ramp)
	}
	if from < to {
		return min(from+step, to)
	}
	return max(from-step, to)
}

func ramp(samples []int16, from, to float32, ramp int) float32 {
	if from == 1 && to == 1 {
		return 1
	}
	step := float32(1)
	if ramp > 0 {
		step = 1 / float32(ramp)
	}
	g := from
	for i, v := range samples {
		switch {
		case g < to:
			g = min(g+step, to)
		case g > to:
			g = max(g-step, to)
		}
		samples[i] = int16(float32(v) * g)
	}
	return g
}

func (l *lane) next(n int) []int16 {
	if l.times <= 1 || l.channels < 1 {
		chunk := l.Next(n)
		l.pulled += uint64(len(chunk))
		return chunk
	}
	raw := l.Next(n * l.times)
	l.pulled += uint64(len(raw))
	frames := len(raw) / (l.channels * l.times)
	size := frames * l.channels
	if cap(l.fast) < size {
		l.fast = make([]int16, size)
	}
	out := l.fast[:size]
	for f := range frames {
		for c := range l.channels {
			var sum int32
			for k := range l.times {
				sum += int32(raw[(f*l.times+k)*l.channels+c])
			}
			out[f*l.channels+c] = int16(sum / int32(l.times))
		}
	}
	return out
}

func (b *Bus) lane(s schema.Stream) *lane {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s)
}

func (b *Bus) held(s schema.Stream) *lane {
	if b.lanes == nil {
		b.lanes = map[schema.Stream]*lane{}
	}
	l, ok := b.lanes[s]
	if !ok {
		l = &lane{gain: 1, duck: 1, ducked: 1}
		b.lanes[s] = l
	}
	return l
}

func (b *Bus) Push(s schema.Stream, samples []int16) { b.lane(s).Push(samples) }

func (b *Bus) Overlay(s schema.Stream, samples []int16) { b.lane(s).Overlay(samples) }

func (b *Bus) Take(s schema.Stream) []int16 { return b.lane(s).Take() }

func (b *Bus) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.lanes {
		l.Clear()
	}
}

func (b *Bus) ClearStream(s schema.Stream) { b.lane(s).Clear() }

func (b *Bus) StreamLen(s schema.Stream) int { return b.lane(s).Len() }

func (b *Bus) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	var most int
	for _, l := range b.lanes {
		most = max(most, l.Len())
	}
	return most
}

func (b *Bus) SetGain(s schema.Stream, gain float32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).gain = max(gain, 0)
}

func (b *Bus) Duck(s schema.Stream, gain float32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).duck = max(gain, 0)
}

func (b *Bus) SetSpeed(s schema.Stream, times, channels int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := b.held(s)
	l.times, l.channels = max(times, 1), channels
}

func (b *Bus) Gain(s schema.Stream) float32 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).level()
}

func (b *Bus) Mute(s schema.Stream, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).muted = on
}

func (b *Bus) Muted(s schema.Stream) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).muted
}

func (b *Bus) Heard(s schema.Stream, within time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, ok := b.lanes[s]
	return ok && !l.heard.IsZero() && time.Since(l.heard) <= within
}

func (b *Bus) Pulled(s schema.Stream) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).pulled
}

func (b *Bus) HeardAt(s schema.Stream, frame uint64, channels int) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).heardAt(frame, channels)
}

func (b *Bus) Attach(src Source) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.src = src
}

func (b *Bus) Next(at uint64, out []int32) (queued int, rendered bool) {
	queued, rendered = b.gather(at, len(out))
	b.sum(out)
	return queued, rendered
}

// Parts and their samples are reused by the next call.
func (b *Bus) Parts(at uint64, n int) (parts []Part, queued int, rendered bool) {
	queued, rendered = b.gather(at, n)
	return b.parts, queued, rendered
}

func (b *Bus) gather(at uint64, n int) (queued int, rendered bool) {
	b.parts = b.parts[:0]
	now := time.Now()
	b.mu.Lock()
	silent := b.held(schema.StreamMain).muted
	level := func(l *lane) float32 {
		if silent {
			return 0
		}
		return l.level()
	}
	media := b.held(schema.StreamMedia)
	from := media.ducked
	for s, l := range b.lanes {
		before := l.pulled
		chunk := l.next(n)
		l.remember(mark{at: at, span: n, before: before, got: int(l.pulled - before)})
		queued = max(queued, len(chunk))
		start := l.ducked
		l.ducked = ramp(chunk, start, l.duck, b.Ramp)
		l.ducked = advance(l.ducked, l.duck, n-len(chunk), b.Ramp)
		if len(chunk) > 0 {
			b.parts = append(b.parts, Part{Stream: s, Samples: chunk, Level: level(l)})
			l.heard = now
		}
	}
	src, gain, duck, ramping := b.src, level(media), media.duck, b.Ramp
	if src != nil {
		media.heard = now
	}
	b.mu.Unlock()

	if src == nil {
		return queued, false
	}
	if cap(b.srcBuf) < n {
		b.srcBuf = make([]int16, n)
	}
	buf := b.srcBuf[:n]
	clear(buf)
	src.Render(at, buf)
	ramp(buf, from, duck, ramping)
	b.parts = append(b.parts, Part{Stream: schema.StreamMedia, Samples: buf, Level: gain})
	return queued, true
}

func (b *Bus) sum(out []int32) {
	clear(out)
	for _, p := range b.parts {
		add(out, p.Samples, p.Level)
	}
}

func add(into []int32, samples []int16, gain float32) {
	switch gain {
	case 0:
	case 1:
		for i, v := range samples {
			into[i] += int32(v)
		}
	default:
		for i, v := range samples {
			into[i] += int32(float32(v) * gain)
		}
	}
}
