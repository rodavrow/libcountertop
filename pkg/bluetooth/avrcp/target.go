package avrcp

import (
	"encoding/binary"
	"slices"
	"strconv"
	"sync"
	"time"
)

type Target struct {
	Pressed func(op byte)
	Playing func() (Track, Progress)
	Listing func() []Track
	Pick    func(i int)

	mu         sync.Mutex
	status     watch
	track      watch
	position   watch
	nowPlaying watch
	listed     []string
	last       Progress
	shown      Track
	told       time.Duration
	toldAt     time.Time
}

type watch struct {
	label    byte
	waiting  bool
	interval time.Duration
}

const seekSlack = time.Second

var panelInfo = []byte{0x07, SubunitPanel << 3, 0xff, 0xff, 0xff}

func (t *Target) now() (Track, Progress) {
	if t.Playing == nil {
		return Track{}, Progress{Status: StatusStopped}
	}
	return t.Playing()
}

func (t *Target) Answer(m Transport) ([]Transport, error) {
	if m.Type != MessageCommand {
		return nil, nil
	}
	frame, err := ParseAVC(m.Payload)
	if err != nil {
		return nil, err
	}
	reply := func(a AVC) []Transport {
		return []Transport{{Label: m.Label, Type: MessageResponse, Payload: a.Marshal()}}
	}

	switch frame.Opcode {
	case OpPassThrough:
		op, released, err := Button(frame)
		if err != nil {
			return nil, err
		}
		if !released && t.Pressed != nil {
			t.Pressed(op)
		}
		frame.Code = Accepted
		return reply(frame), nil

	case OpUnitInfo, OpSubunitInfo:
		frame.Code = Stable
		frame.Operands = panelInfo
		return reply(frame), nil

	case OpVendorDependent:
		p, err := ParsePDU(frame.Operands)
		if err != nil {
			break
		}
		if a, ok := t.vendor(m.Label, p); ok {
			return reply(a), nil
		}
	}

	frame.Code = NotImplemented
	return reply(frame), nil
}

func (t *Target) vendor(label byte, p PDU) (AVC, bool) {
	switch p.ID {
	case PDUGetCapabilities:
		if len(p.Params) != 1 {
			return AVC{}, false
		}
		switch p.Params[0] {
		case capabilityCompanies:
			return PDU{ID: PDUGetCapabilities, Params: []byte{
				capabilityCompanies, 1, byte(SIG >> 16), byte(SIG >> 8 & 0xff), byte(SIG & 0xff),
			}}.Frame(Stable), true
		case CapabilityEvents:
			return PDU{ID: PDUGetCapabilities, Params: []byte{
				CapabilityEvents, 4, EventPlaybackStatus, EventTrackChanged, EventPosition,
				EventNowPlaying,
			}}.Frame(Stable), true
		}

	case PDUGetElementAttributes:
		track, _ := t.now()
		return PDU{ID: PDUGetElementAttributes, Params: encodeTrack(track, wanted(p.Params))}.
			Frame(Stable), true

	case PDUGetPlayStatus:
		_, progress := t.now()
		return PDU{ID: PDUGetPlayStatus, Params: playStatus(progress)}.Frame(Stable), true

	case PDUPlayItem:
		return t.play(p.Params), true

	case PDURegisterNotification:
		if len(p.Params) < 1 {
			return AVC{}, false
		}
		track, progress := t.now()
		var list []string
		if p.Params[0] == EventNowPlaying {
			list = titles(t.listing())
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		switch p.Params[0] {
		case EventNowPlaying:
			t.nowPlaying = watch{label: label, waiting: true}
			t.listed = list
			return PDU{ID: PDURegisterNotification, Params: []byte{EventNowPlaying}}.
				Frame(Interim), true
		case EventPlaybackStatus:
			t.status = watch{label: label, waiting: true}
			t.last = progress
			return statusEvent(progress).Frame(Interim), true
		case EventTrackChanged:
			t.track = watch{label: label, waiting: true}
			t.shown = track
			return trackEvent(track).Frame(Interim), true
		case EventPosition:
			interval := time.Second
			if len(p.Params) >= 5 {
				if s := binary.BigEndian.Uint32(p.Params[1:]); s > 0 {
					interval = time.Duration(s) * time.Second
				}
			}
			t.position = watch{label: label, waiting: true, interval: interval}
			t.last, t.shown = progress, track
			t.toldPosition(progress, time.Now())
			return positionEvent(progress).Frame(Interim), true
		}
	}
	return AVC{}, false
}

func (t *Target) toldPosition(p Progress, at time.Time) { t.told, t.toldAt = p.Position, at }

func (t *Target) expected(at time.Time) time.Duration {
	if t.last.Status != StatusPlaying {
		return t.told
	}
	return t.told + at.Sub(t.toldAt)
}

func (t *Target) PositionDue() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.position.waiting || t.last.Status != StatusPlaying {
		return time.Time{}
	}
	return t.toldAt.Add(t.position.interval)
}

func (t *Target) Changed(track Track, progress Progress) []Transport {
	list := titles(t.listing())
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	out := t.listChanged(list)
	if t.position.waiting {
		moved := progress.Position - t.expected(now)
		if progress.Status != t.last.Status || !sameTrack(track, t.shown) ||
			moved > seekSlack || moved < -seekSlack ||
			progress.Status == StatusPlaying && now.Sub(t.toldAt) >= t.position.interval {
			out = append(out, Transport{Label: t.position.label, Type: MessageResponse,
				Payload: positionEvent(progress).Frame(Changed).Marshal()})
			t.position.waiting = false
			t.toldPosition(progress, now)
		}
	}
	if t.status.waiting && progress.Status != t.last.Status {
		out = append(out, Transport{Label: t.status.label, Type: MessageResponse,
			Payload: statusEvent(progress).Frame(Changed).Marshal()})
		t.status.waiting = false
	}
	if t.track.waiting && !sameTrack(track, t.shown) {
		out = append(out, Transport{Label: t.track.label, Type: MessageResponse,
			Payload: trackEvent(track).Frame(Changed).Marshal()})
		t.track.waiting = false
	}
	t.last, t.shown = progress, track
	return out
}

func sameTrack(a, b Track) bool {
	return a.Title == b.Title && a.Artist == b.Artist && a.Album == b.Album && a.Art == b.Art
}

func positionEvent(p Progress) PDU {
	ms := uint32(max(p.Position, 0).Milliseconds())
	if p.Status == StatusStopped {
		ms = 0xffffffff
	}
	return PDU{ID: PDURegisterNotification,
		Params: binary.BigEndian.AppendUint32([]byte{EventPosition}, ms)}
}

func statusEvent(p Progress) PDU {
	return PDU{ID: PDURegisterNotification, Params: []byte{EventPlaybackStatus, p.Status}}
}

func trackEvent(t Track) PDU {
	id := make([]byte, 8)
	if t.Empty() {
		binary.BigEndian.PutUint64(id, ^uint64(0))
	}
	return PDU{ID: PDURegisterNotification, Params: append([]byte{EventTrackChanged}, id...)}
}

func wanted(params []byte) []uint32 {
	if len(params) < 9 || params[8] == 0 {
		return append(slices.Clone(Basics), AttrCoverArt)
	}
	var out []uint32
	for rest := params[9:]; len(rest) >= 4 && len(out) < int(params[8]); rest = rest[4:] {
		out = append(out, binary.BigEndian.Uint32(rest))
	}
	return out
}

func encodeTrack(t Track, attrs []uint32) []byte {
	out := []byte{0}
	for _, a := range attrs {
		var v string
		switch a {
		case AttrTitle:
			v = t.Title
		case AttrArtist:
			v = t.Artist
		case AttrAlbum:
			v = t.Album
		case AttrGenre:
			v = t.Genre
		case AttrTrack:
			v = t.Number
		case AttrTotal:
			v = t.Total
		case AttrDuration:
			if t.Duration > 0 {
				v = strconv.FormatInt(t.Duration.Milliseconds(), 10)
			}
		case AttrCoverArt:
			v = t.Art
		default:
			continue
		}
		if v == "" {
			continue
		}
		out[0]++
		out = binary.BigEndian.AppendUint32(out, a)
		out = binary.BigEndian.AppendUint16(out, UTF8)
		out = binary.BigEndian.AppendUint16(out, uint16(len(v)))
		out = append(out, v...)
	}
	return out
}

func playStatus(p Progress) []byte {
	out := binary.BigEndian.AppendUint32(nil, msOrUnknown(p.Length))
	out = binary.BigEndian.AppendUint32(out, msOrUnknown(p.Position))
	return append(out, p.Status)
}

func msOrUnknown(d time.Duration) uint32 {
	if d <= 0 {
		return 0xffffffff
	}
	return uint32(d.Milliseconds())
}
