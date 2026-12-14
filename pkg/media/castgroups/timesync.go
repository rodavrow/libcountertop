package castgroups

import (
	"encoding/binary"
	"errors"
	"sync"
	"time"
)

const (
	syncPacketSize = 20
	syncRequest    = 1
	syncReply      = 2
	syncWindow     = 32
)

var ErrNotSyncReply = errors.New("castgroups: not a time sync reply")

type syncSample struct {
	rtt    time.Duration
	offset time.Duration
}

type Sync struct {
	start time.Time

	mu      sync.Mutex
	samples [syncWindow]syncSample
	n       int
	next    int
}

func NewSync(start time.Time) *Sync {
	return &Sync{start: start}
}

func (s *Sync) local(now time.Time) time.Duration {
	return now.Sub(s.start)
}

func (s *Sync) Request(now time.Time) []byte {
	p := make([]byte, syncPacketSize)
	binary.BigEndian.PutUint16(p, syncRequest)
	binary.BigEndian.PutUint64(p[4:], uint64(s.local(now)/time.Microsecond))
	return p
}

func (s *Sync) Reply(p []byte, now time.Time) error {
	if len(p) < syncPacketSize || binary.BigEndian.Uint16(p) != syncReply {
		return ErrNotSyncReply
	}
	sent := time.Duration(binary.BigEndian.Uint64(p[4:])) * time.Microsecond
	leader := time.Duration(binary.BigEndian.Uint64(p[12:])) * time.Microsecond
	received := s.local(now)
	rtt := received - sent
	if rtt < 0 {
		return ErrNotSyncReply
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.samples[s.next] = syncSample{rtt: rtt, offset: leader + rtt/2 - received}
	s.next = (s.next + 1) % syncWindow
	s.n = min(s.n+1, syncWindow)
	return nil
}

func (s *Sync) best() (syncSample, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n == 0 {
		return syncSample{}, false
	}
	b := s.samples[0]
	for _, x := range s.samples[1:s.n] {
		if x.rtt < b.rtt {
			b = x
		}
	}
	return b, true
}

func (s *Sync) Leader(now time.Time) (time.Duration, bool) {
	b, ok := s.best()
	if !ok {
		return 0, false
	}
	return s.local(now) + b.offset, true
}

func (s *Sync) Local(leader time.Duration) (time.Time, bool) {
	b, ok := s.best()
	if !ok {
		return time.Time{}, false
	}
	return s.start.Add(leader - b.offset), true
}

func (s *Sync) RoundTrip() (time.Duration, bool) {
	b, ok := s.best()
	return b.rtt, ok
}

func Respond(p []byte, leader time.Duration) ([]byte, bool) {
	if len(p) < syncPacketSize || binary.BigEndian.Uint16(p) != syncRequest {
		return nil, false
	}
	r := make([]byte, syncPacketSize)
	binary.BigEndian.PutUint16(r, syncReply)
	copy(r[4:12], p[4:12])
	binary.BigEndian.PutUint64(r[12:], uint64(leader/time.Microsecond))
	return r, true
}
