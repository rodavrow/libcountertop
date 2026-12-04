package callvideo

import (
	"errors"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"

	display "github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/display/surface"
	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
)

type Stream struct{ l *layer }

func NewStream(d Display, codec, id uint32, z int) *Stream {
	return &Stream{l: &layer{display: d, codec: codec, id: id, z: z, box: fullScreen}}
}

func (s *Stream) Show(f rtc.Frame) {
	if s.Refused() {
		return
	}
	if f.Key {
		if sz, ok := sized(s.l.codec, f.Data); ok {
			s.l.mu.Lock()
			moved := sz != s.l.size
			s.l.mu.Unlock()
			if moved {
				s.l.update(sz, false)
			}
		}
	}
	s.l.Show(f)
}

func (s *Stream) Refused() bool {
	st := s.l.stats()
	return st.Shown == 0 && errors.Is(st.Failed, surface.Broken)
}

// NeedsKey reports a decoder that is open and waiting for a keyframe to start on.
func (s *Stream) NeedsKey() bool {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	return s.l.open && s.l.keying.wants()
}

// Place fits the stream inside box, in screen coordinates for the current orientation, at depth
// z, and shows it once it has a picture. A positive z puts it above the interface.
func (s *Stream) Place(box display.Rect, z int) {
	s.l.mu.Lock()
	s.l.box = func(int, int) display.Rect { return box }
	s.l.z = z
	sz := s.l.size
	s.l.mu.Unlock()
	s.l.update(sz, false)
}

// Cover scales the picture until it covers its box, centred, with what falls outside the box left
// to be cropped by the screen's edge; off keeps the whole picture inside the box. Only a box that
// spans the screen crops cleanly.
func (s *Stream) Cover(on bool) {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	if s.l.cover == on {
		return
	}
	s.l.cover = on
	if c := s.l.display.Helper(); c != nil && s.l.shown {
		s.l.place(c)
	}
}

// Delay shows each frame d after it arrives instead of the usual lag, to wait for audio that
// takes a longer path to the speaker.
func (s *Stream) Delay(d time.Duration) {
	s.l.mu.Lock()
	s.l.lag = d
	s.l.mu.Unlock()
}

// Hide keeps decoding but takes the picture off the screen, so showing it again needs no
// keyframe.
func (s *Stream) Hide() {
	s.l.mu.Lock()
	sz := s.l.size
	s.l.mu.Unlock()
	s.l.update(sz, true)
}

func (s *Stream) Reorient() { s.l.reorient() }

func (s *Stream) Fitted(vw, vh int) (display.Rect, bool) {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	if s.l.size.Width == 0 || s.l.size.Height == 0 {
		return display.Rect{}, false
	}
	return s.l.fitted(vw, vh), true
}

func (s *Stream) Zoom(z display.Zoom) {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	if s.l.zoom == z {
		return
	}
	s.l.zoom = z
	if c := s.l.display.Helper(); c != nil && s.l.shown {
		s.l.place(c)
	}
}

func (s *Stream) Stats() call.LayerStats { return s.l.stats() }

func (s *Stream) Close() { s.l.close() }

func sized(codec uint32, annexB []byte) (Size, bool) {
	if codec == surface.HEVC {
		return sizedHEVC(annexB)
	}
	var au h264.AnnexB
	if err := au.Unmarshal(annexB); err != nil {
		return Size{}, false
	}
	for _, n := range au {
		if len(n) == 0 || h264.NALUType(n[0]&0x1f) != h264.NALUTypeSPS {
			continue
		}
		var sps h264.SPS
		if err := sps.Unmarshal(n); err != nil {
			return Size{}, false
		}
		return Size{Width: sps.Width(), Height: sps.Height()}, true
	}
	return Size{}, false
}

func sizedHEVC(annexB []byte) (Size, bool) {
	var au h264.AnnexB
	if err := au.Unmarshal(annexB); err != nil {
		return Size{}, false
	}
	for _, n := range au {
		if len(n) < 2 || h265.NALUType((n[0]>>1)&0x3f) != h265.NALUType_SPS_NUT {
			continue
		}
		var sps h265.SPS
		if err := sps.Unmarshal(n); err != nil {
			return Size{}, false
		}
		return Size{Width: sps.Width(), Height: sps.Height()}, true
	}
	return Size{}, false
}
