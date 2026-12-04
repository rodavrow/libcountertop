package rtc

import "time"

// stamps turns a track's 32-bit RTP timestamps into times since its first frame. The timestamps
// wrap every 13 hours at the video clock rate, and a session outlives that, so the ticks are
// counted on from frame to frame.
type stamps struct {
	started bool
	last    uint32
	ticks   int64
}

func (s *stamps) at(ts uint32) time.Duration {
	if !s.started {
		s.last, s.started = ts, true
	}
	// The signed step lets a frame that arrives late land before its neighbour.
	s.ticks += int64(int32(ts - s.last))
	s.last = ts
	whole, part := s.ticks/videoClock, s.ticks%videoClock
	return time.Duration(whole)*time.Second + time.Duration(part)*time.Second/videoClock
}
