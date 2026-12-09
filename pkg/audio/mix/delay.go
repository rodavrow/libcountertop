package mix

import "time"

const DelayStep = 10 * time.Millisecond

func DelaySamples(d time.Duration, rate, channels int) int {
	d = d.Truncate(DelayStep)
	if d <= 0 {
		return 0
	}
	return int(d.Microseconds()) * rate / 1_000_000 * channels
}

type Delay[T int16 | int32 | float32] struct {
	ring []T
	at   int
}

func (d *Delay[T]) Set(samples int) {
	samples = max(samples, 0)
	if samples == len(d.ring) {
		return
	}
	oldest := append(append([]T(nil), d.ring[d.at:]...), d.ring[:d.at]...)
	next := make([]T, samples)
	if samples >= len(oldest) {
		copy(next[samples-len(oldest):], oldest)
	} else {
		copy(next, oldest[len(oldest)-samples:])
	}
	d.ring, d.at = next, 0
}

func (d *Delay[T]) Len() int { return len(d.ring) }

func (d *Delay[T]) Run(samples []T) {
	if len(d.ring) == 0 {
		return
	}
	for i, v := range samples {
		samples[i], d.ring[d.at] = d.ring[d.at], v
		if d.at++; d.at == len(d.ring) {
			d.at = 0
		}
	}
}
