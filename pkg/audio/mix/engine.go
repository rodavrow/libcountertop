package mix

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/ducking"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type Output interface {
	Render(parts []Part, out []int16)
	Write(ctx context.Context, out []int16) error
	Delay() time.Duration
}

type Hearer interface {
	Played(out, room []int16, from uint64)
}

type Placed interface {
	InRoom() bool
}

type Carrier interface {
	Carries(schema.Stream) bool
}

type Format struct {
	Rate     int
	Channels int
	Period   int
}

type route struct {
	out  Output
	hold Delay[int16]
	buf  []int16

	delay    time.Duration
	measured bool
	held     time.Duration
}

func (r *route) sized(n int) {
	if cap(r.buf) < n {
		r.buf = make([]int16, n)
	}
	r.buf = r.buf[:n]
}

const delaySmoothing = time.Second

func (r *route) settle(weight float64) time.Duration {
	raw := r.out.Delay()
	if !r.measured {
		r.delay, r.measured = raw, true
	} else {
		r.delay += time.Duration(float64(raw-r.delay) * weight)
	}
	return r.delay
}

func (r *route) holdFor(lag time.Duration, f Format) int {
	want := max(lag-r.delay, 0)
	if want-r.held >= DelayStep || r.held-want >= DelayStep {
		was := r.held
		r.held = want.Truncate(DelayStep)
		slog.Debug("audio hold", "output", fmt.Sprintf("%T", r.out), "from_ms", was.Milliseconds(),
			"to_ms", r.held.Milliseconds(), "lag_ms", lag.Milliseconds(),
			"delay_ms", r.delay.Milliseconds())
	}
	return DelaySamples(r.held, f.Rate, f.Channels)
}

type Engine struct {
	Format
	Bus

	DuckDB func() float64

	mu     sync.Mutex
	board  *route
	others []*route
	local  bool
	tap    Tap

	tapHold Delay[int16]
	tapSum  []int32
	tapBuf  []int16

	roomHold Delay[int16]
	roomSum  []int32
	roomBuf  []int16

	leftover []Part

	clock   sync.Mutex
	written uint64
	frame   uint64
	at      time.Time
	lag     time.Duration

	fed       bool
	feeding   atomic.Bool
	active    atomic.Bool
	splices   atomic.Uint64
	underruns atomic.Uint64
}

func (e *Engine) Splices() uint64   { return e.splices.Load() }
func (e *Engine) Underruns() uint64 { return e.underruns.Load() }
func (e *Engine) Feeding() bool     { return e.feeding.Load() }
func (e *Engine) Active() bool      { return e.active.Load() }
func (e *Engine) SetActive(on bool) { e.active.Store(on) }

const duckRamp = 60 * time.Millisecond

func NewEngine(f Format, board Output) *Engine {
	e := &Engine{Format: f, board: &route{out: board}, local: true}
	e.Ramp = int(time.Duration(f.Rate*f.Channels) * duckRamp / time.Second)
	return e
}

func (e *Engine) Add(o Output) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.others {
		if r.out == o {
			return
		}
	}
	e.others = append(e.others, &route{out: o})
}

func (e *Engine) Remove(o Output) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, r := range e.others {
		if r.out == o {
			e.others = append(e.others[:i], e.others[i+1:]...)
			return
		}
	}
}

func (e *Engine) SetLocal(on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.local = on
}

func (e *Engine) SetTap(t Tap) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tap = t
}

func (e *Engine) DuckMedia(on bool) {
	gain := float32(1)
	if on {
		db := float64(ducking.DefaultDB)
		if e.DuckDB != nil {
			db = e.DuckDB()
		}
		gain = ducking.Gain(db)
	}
	e.Duck(schema.StreamMedia, gain)
}

func (e *Engine) uncarried(parts []Part, others []*route) []Part {
	out := e.leftover[:0]
	for _, p := range parts {
		carried := false
		for _, r := range others {
			c, ok := r.out.(Carrier)
			if !ok || c.Carries(p.Stream) {
				carried = true
				break
			}
		}
		if !carried {
			out = append(out, p)
		}
	}
	e.leftover = out
	return out
}

func (e *Engine) routes() (board *route, others []*route, local bool, tap Tap) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.board, append([]*route(nil), e.others...), e.local || len(e.others) == 0, e.tap
}

func (e *Engine) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if err := e.period(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
	return nil
}

func (e *Engine) period(ctx context.Context) error {
	n := e.Period * e.Channels
	board, others, local, tap := e.routes()

	e.clock.Lock()
	from := e.written
	e.clock.Unlock()
	parts, queued, rendered := e.Parts(from, n)
	switch {
	case queued > 0 && queued < n:
		e.splices.Add(1)
	case queued == 0 && e.fed:
		e.underruns.Add(1)
	}
	e.fed = queued > 0 || rendered
	boardParts := parts
	if !local {
		boardParts = e.uncarried(parts, others)
	}
	plays := local || len(boardParts) > 0
	e.feeding.Store(e.fed && plays)

	weight := float64(time.Duration(e.Period)*time.Second/time.Duration(e.Rate)) /
		float64(delaySmoothing)
	lag := time.Duration(0)
	for _, r := range others {
		lag = max(lag, r.settle(weight))
	}
	if boardDelay := board.settle(weight); local {
		lag = max(lag, boardDelay)
	}

	var room []int32
	if len(others) > 0 {
		if cap(e.roomSum) < n {
			e.roomSum, e.roomBuf = make([]int32, n), make([]int16, n)
		}
		room = e.roomSum[:n]
		clear(room)
	}
	for _, r := range others {
		r.sized(n)
		r.out.Render(parts, r.buf)
		if p, ok := r.out.(Placed); ok && p.InRoom() {
			for i, v := range r.buf {
				room[i] += int32(v)
			}
		}
		r.hold.Set(r.holdFor(lag, e.Format))
		r.hold.Run(r.buf)
		if h, ok := r.out.(Hearer); ok {
			h.Played(r.buf, nil, from)
		}
	}

	board.sized(n)
	if plays {
		board.out.Render(boardParts, board.buf)
	} else {
		clear(board.buf)
	}
	held := board.holdFor(lag, e.Format)
	board.hold.Set(held)
	board.hold.Run(board.buf)
	var heard []int16
	if room != nil {
		heard = e.roomBuf[:n]
		for i, v := range room {
			heard[i] = Clamp(v)
		}
		e.roomHold.Set(held)
		e.roomHold.Run(heard)
	}
	if h, ok := board.out.(Hearer); ok {
		h.Played(board.buf, heard, from)
	}

	if tap != nil {
		e.offer(tap, parts, n, lag)
	}

	for _, r := range others {
		_ = r.out.Write(ctx, r.buf)
	}
	if err := board.out.Write(ctx, board.buf); err != nil {
		return err
	}

	e.clock.Lock()
	e.written += uint64(e.Period)
	e.frame, e.at, e.lag = e.written, time.Now(), lag
	e.clock.Unlock()
	return nil
}

func (e *Engine) offer(tap Tap, parts []Part, n int, lag time.Duration) {
	if cap(e.tapSum) < n {
		e.tapSum, e.tapBuf = make([]int32, n), make([]int16, n)
	}
	sum, buf := e.tapSum[:n], e.tapBuf[:n]
	clear(sum)
	for _, p := range parts {
		add(sum, p.Samples, p.Level)
	}
	for i, v := range sum {
		buf[i] = Clamp(v)
	}
	e.tapHold.Set(DelaySamples(lag, e.Rate, e.Channels))
	e.tapHold.Run(buf)
	tap.Offer(buf)
}

func (e *Engine) Written() uint64 {
	e.clock.Lock()
	defer e.clock.Unlock()
	return e.written
}

func (e *Engine) Latency() time.Duration {
	e.clock.Lock()
	defer e.clock.Unlock()
	return e.lag
}

func (e *Engine) When(frame uint64) time.Time {
	e.clock.Lock()
	defer e.clock.Unlock()
	if e.at.IsZero() {
		return time.Now()
	}
	ahead := (int64(frame) - int64(e.frame)) * int64(time.Second) / int64(e.Rate)
	return e.at.Add(e.lag + time.Duration(ahead))
}

func (e *Engine) FrameAt(t time.Time) uint64 {
	e.clock.Lock()
	defer e.clock.Unlock()
	if e.at.IsZero() {
		return 0
	}
	since := t.Sub(e.at) - e.lag
	frame := int64(e.frame) + int64(since)*int64(e.Rate)/int64(time.Second)
	return uint64(max(frame, 0))
}

func (e *Engine) Heard(s schema.Stream) uint64 {
	return e.HeardAt(s, e.FrameAt(time.Now()), e.Channels) / uint64(e.Channels)
}

type Lane struct {
	e      *Engine
	stream schema.Stream
}

func (e *Engine) Lane(s schema.Stream) Lane { return Lane{e: e, stream: s} }

func (l Lane) Play(samples []int16)    { l.e.Push(l.stream, samples) }
func (l Lane) Overlay(samples []int16) { l.e.Overlay(l.stream, samples) }
func (l Lane) Take() []int16           { return l.e.Take(l.stream) }
func (l Lane) Queued() int             { return l.e.StreamLen(l.stream) / l.e.Channels }
func (l Lane) Drain()                  { l.e.ClearStream(l.stream) }
func (l Lane) Speed(times int)         { l.e.SetSpeed(l.stream, times, l.e.Channels) }
func (l Lane) Heard() uint64           { return l.e.Heard(l.stream) }
func (l Lane) Pulled() uint64          { return l.e.Pulled(l.stream) / uint64(l.e.Channels) }

func (l Lane) Lead() time.Duration {
	return time.Duration(l.Queued())*time.Second/time.Duration(l.e.Rate) + l.e.Latency()
}
