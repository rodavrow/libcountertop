package timed

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

const holdMax = 60 * Rate

// The spec suggests dropping or repeating one frame per period, and allows one silence step or skip on a start.
const (
	driftGain = 0.02
	driftBand = Rate / 500
	snapBand  = Rate / 100

	maxSnap = 2 * Rate
)

type Output struct {
	name     string
	p        Sink
	controls Controls
	clock    Clock

	mu     sync.Mutex
	ready  bool
	held   bool
	frozen bool

	base   uint64
	played uint64
	queue  queue

	anchored bool
	frame    uint64
	at       int64

	drift     float64
	corrected int64

	nextReport uint64

	now func() int64

	late    atomic.Int64
	dropped atomic.Int64
}

func NewOutput(name string, p Sink, controls ...Controls) *Output {
	o := &Output{name: name, p: p}
	if len(controls) > 0 {
		o.controls = controls[0]
	}
	return o
}

func (o *Output) Use(clock Clock) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.clock = clock
}

func (o *Output) Open(sampleRate, channels, bitDepth int) error {
	if sampleRate != Rate || channels != Channels || bitDepth != Bits {
		return fmt.Errorf("%s: cannot play %d Hz/%dch/%d-bit, the speaker is %d/%d/%d",
			o.name, sampleRate, channels, bitDepth, Rate, Channels, Bits)
	}

	o.mu.Lock()
	if o.queue.capacity() == 0 {
		o.queue = newQueue(queueFrames)
	}
	o.ready = true
	o.mu.Unlock()

	o.p.Attach(o)
	return nil
}

func (o *Output) Close() {
	o.p.Attach(nil)

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ready = false
	o.reset()
}

func (o *Output) Write(at int64, samples []int16) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.ready {
		o.dropped.Add(1)
		return
	}

	frame := o.frameFor(at)
	if frame > o.played && frame-o.played > holdMax {
		o.dropped.Add(1)
		return
	}

	span := uint64(len(samples) / Channels)
	if frame+span <= o.played {
		o.late.Add(1)
		return
	}
	if frame < o.played {
		samples = samples[(o.played-frame)*Channels:]
		frame = o.played
	}

	if o.queue.frames() == 0 {
		o.base = frame
	}
	if frame < o.base {
		if o.base-frame > uint64(o.queue.room()) {
			o.dropped.Add(1)
			return
		}
		o.queue.lead(int(o.base - frame))
		o.base = frame
	}
	if frame-o.base >= uint64(o.queue.capacity()) {
		o.dropped.Add(1)
		return
	}

	if o.queue.put(int(frame-o.base), samples) < len(samples)/Channels {
		o.dropped.Add(1)
	}
}

func (o *Output) frameFor(at int64) uint64 {
	if o.anchored {
		return uint64(int64(o.frame) + (at-o.at)*Rate/1e6)
	}

	due := o.clock.Local(at)
	o.frame = o.p.FrameAt(due)
	o.at = at
	o.anchored = true
	o.played = o.frame

	slog.Debug(o.name+" anchored", "frame", o.frame, "ahead_ms", time.Until(due).Milliseconds(),
		"lead_ms", (at-o.clock.Now())/1000, "synced", o.clock.Synced())
	return o.frame
}

func (o *Output) Render(from uint64, buf []int16) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.frozen {
		return
	}
	if from > o.played {
		o.played = from
	}

	if from > o.base {
		o.queue.drop(int(min(from-o.base, uint64(o.queue.frames()))))
		o.base = from
	}

	if o.held || !o.ready || from < o.base {
		return
	}
	o.correct(from)
	o.queue.read(buf)
}

func (o *Output) correct(from uint64) {
	if !o.anchored || o.queue.frames() < 2 {
		return
	}
	now := o.now
	if now == nil {
		if o.clock == nil || !o.clock.Synced() {
			return
		}
		now = o.clock.Now
	}

	want := int64(o.frame) + (now()-o.at)*Rate/1e6

	off := float64(int64(o.heard(from)) - want)
	o.drift += (off - o.drift) * driftGain

	if from >= o.nextReport {
		o.nextReport = from + Rate
		slog.Debug(o.name+" correction", "off_ms", int64(off)*1000/Rate,
			"drift_ms", int64(o.drift)*1000/Rate, "from", from, "want", want,
			"anchor_frame", o.frame, "corrected", o.corrected,
			"queued_ms", int64(o.queue.frames())*1000/Rate)
	}

	if off > maxSnap || off < -maxSnap {
		slog.Warn(o.name+" re-anchoring", "off_s", int64(off)/Rate)
		o.anchored = false
		o.drift = 0
		return
	}

	switch {
	case o.drift > snapBand:
		n := o.queue.lead(int(o.drift))
		o.frame += uint64(n)
		o.corrected += int64(n)
		o.drift = 0
		slog.Debug(o.name+" snapped later", "ms", n*1000/Rate)
	case o.drift < -snapBand:
		n := min(int(-o.drift), o.queue.frames()-1)
		o.queue.drop(n)
		o.frame -= uint64(n)
		o.corrected -= int64(n)
		o.drift = 0
		slog.Debug(o.name+" snapped earlier", "ms", n*1000/Rate)
	case o.drift > driftBand:
		if !o.queue.repeat() {
			return
		}
		o.frame++
		o.drift--
		o.corrected++
	case o.drift < -driftBand:
		o.queue.drop(1)
		o.frame--
		o.drift++
		o.corrected--
	}
}

func (o *Output) Drifting() (drift float64, corrected int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.drift, o.corrected
}

func (o *Output) Flush() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reset()
}

func (o *Output) Freeze() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.frozen = true
}

func (o *Output) Thaw(by time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.frozen && o.queue.frames() > 0 && by > 0 {
		o.base += uint64(by * Rate / time.Second)
	}
	o.frozen = false
}

func (o *Output) reset() {
	o.queue.reset()
	o.base = 0
	o.anchored = false
	o.drift = 0
	o.frozen = false
}

func (o *Output) Misses() (late, dropped int64) { return o.late.Load(), o.dropped.Load() }

func (o *Output) QueuedMs() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return int(int64(o.queue.frames()) * 1000 / Rate)
}

func (o *Output) SetVolume(level int) {
	if o.controls.Volume != nil {
		o.controls.Volume.Set(max(0, min(level, 100)))
	}
}

func (o *Output) SetMuted(muted bool) {
	if o.controls.Media != nil {
		o.controls.Media.Mute(muted)
	}
}

func (o *Output) Stand(down bool) {
	o.mu.Lock()
	was := o.held
	o.held = down
	o.mu.Unlock()
	if was != down {
		slog.Info(o.name+" standing", "down", down, "queued_ms", o.QueuedMs())
	}
}

func (o *Output) MixAnnouncements() bool { return true }

func (o *Output) heard(from uint64) uint64 {
	if o.p == nil {
		return from
	}
	return o.p.FrameAt(time.Now())
}

func (o *Output) Volume() int {
	if o.controls.Volume != nil {
		return max(0, min(o.controls.Volume.Level(), 100))
	}
	return 100
}
