package aec

import (
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"
)

type Ring struct {
	mu   sync.Mutex
	ring []int16
	next uint64
}

func NewRing(frames int) *Ring { return &Ring{ring: make([]int16, frames)} }

func (r *Ring) Commit(from uint64, mono []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	size := uint64(len(r.ring))
	for i, v := range mono {
		r.ring[(from+uint64(i))%size] = v
	}
	r.next = from + uint64(len(mono))
}

func (r *Ring) Read(from uint64, dst []int16) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	size := uint64(len(r.ring))
	end := from + uint64(len(dst))
	if end > r.next || end < from || r.next-from > size {
		return false
	}
	for i := range dst {
		dst[i] = r.ring[(from+uint64(i))%size]
	}
	return true
}

const (
	estimates  = 64
	staleAfter = 100 * time.Millisecond
)

type Align struct {
	Rate     int
	Pipeline int64

	seen   [estimates]int64
	n      int
	offset int64
	locked bool
}

func (a *Align) Observe(capturing uint64, at time.Time, playing uint64, played time.Time) {
	if at.Sub(played) > staleAfter || played.Sub(at) > staleAfter {
		a.n, a.locked = 0, false
		return
	}
	since := int64(math.Round(at.Sub(played).Seconds() * float64(a.Rate)))
	d := int64(playing) - int64(capturing) + since
	a.seen[a.n%estimates] = d
	a.n++

	sorted := slices.Clone(a.seen[:min(a.n, estimates)])
	slices.Sort(sorted)
	median := sorted[len(sorted)/2]
	relock := int64(a.Rate / 1000)
	if !a.locked || median-a.offset > relock || a.offset-median > relock {
		if a.locked {
			slog.Debug("echo reference moved", "from", a.offset, "to", median)
		}
		a.offset, a.locked = median, true
	}
}

func (a *Align) Start(first uint64) (uint64, bool) {
	at := int64(first) + a.offset - a.Pipeline - int64(a.Rate/500)
	if !a.locked || at < 0 {
		return 0, false
	}
	return uint64(at), true
}

func (a *Align) Offset() int64 { return a.offset }

func (a *Align) Locked() bool { return a.locked }
