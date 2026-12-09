package a2dp

import (
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avrcp"
	"github.com/ygelfand/libcountertop/pkg/media/pcm"
)

var _ pcm.Producer = (*Sink)(nil)

func (s *Sink) Stand(down bool) {
	s.mu.Lock()
	first := down && !s.down
	s.down = down
	if first {
		s.drift.Reset()
	}
	s.mu.Unlock()

	if !first || !s.audible() {
		return
	}

	s.options.Queue.Drain()
	s.press(avrcp.OpPause)
}
