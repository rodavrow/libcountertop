package avrcp

import (
	"encoding/binary"
	"slices"
)

const PDUPlayItem = 0x74

const (
	BrowseDoesNotExist = 0x09
	BrowseInvalidScope = 0x0a
	BrowseOutOfRange   = 0x0b
)

const charsetUTF8 = 0x006a

func (t *Target) listing() []Track {
	if t.Listing == nil {
		return nil
	}
	return t.Listing()
}

func titles(list []Track) []string {
	out := make([]string, len(list))
	for i, tr := range list {
		out[i] = tr.Title + "\x00" + tr.Artist + "\x00" + tr.Art
	}
	return out
}

const browseOverhead = avctpHeader + browseHeader

func (t *Target) Browse(m Transport, room int) []Transport {
	if m.Type != MessageCommand {
		return nil
	}
	b, err := ParseBrowse(m.Payload)
	if err != nil {
		return []Transport{Reject(BrowseBadCommand).Response(m.Label)}
	}
	answer := func(params []byte) []Transport {
		return []Transport{Browse{ID: b.ID, Params: params}.Response(m.Label)}
	}
	if len(b.Params) < 1 {
		return answer([]byte{BrowseBadParameter})
	}
	if b.ID != BrowseTotalItems && b.ID != BrowseFolderItems && b.ID != BrowseItemAttrs {
		return []Transport{Reject(BrowseBadCommand).Response(m.Label)}
	}
	if b.Params[0] != ScopeNowPlaying {
		return answer([]byte{BrowseInvalidScope})
	}
	list := t.listing()

	switch b.ID {
	case BrowseTotalItems:
		return answer(binary.BigEndian.AppendUint32([]byte{BrowseOK, 0, 0}, uint32(len(list))))

	case BrowseFolderItems:
		if len(b.Params) < 10 {
			return answer([]byte{BrowseBadParameter})
		}
		start, end := binary.BigEndian.Uint32(b.Params[1:]), binary.BigEndian.Uint32(b.Params[5:])
		if int(start) >= len(list) || end < start {
			return answer([]byte{BrowseOutOfRange})
		}
		end = min(end, uint32(len(list)-1))
		attrs := asks(b.Params[9:])
		const head = 5
		var items []byte
		count := 0
		for i := start; i <= end; i++ {
			item := listedItem(uint64(i)+1, list[i], attrs)
			if count > 0 && browseOverhead+head+len(items)+len(item) > room {
				break
			}
			items = append(items, item...)
			count++
		}
		out := binary.BigEndian.AppendUint16([]byte{BrowseOK, 0, 0}, uint16(count))
		return answer(append(out, items...))

	default:
		if len(b.Params) < 12 {
			return answer([]byte{BrowseBadParameter})
		}
		i := binary.BigEndian.Uint64(b.Params[1:])
		if i == 0 || i > uint64(len(list)) {
			return answer([]byte{BrowseDoesNotExist})
		}
		return answer(append([]byte{BrowseOK}, encodeTrack(list[i-1], asks(b.Params[11:]))...))
	}
}

func asks(params []byte) []uint32 {
	if len(params) < 1 || params[0] == 0 {
		return append(slices.Clone(Basics), AttrCoverArt)
	}
	if params[0] == 0xff {
		return nil
	}
	var out []uint32
	for rest := params[1:]; len(rest) >= 4 && len(out) < int(params[0]); rest = rest[4:] {
		out = append(out, binary.BigEndian.Uint32(rest))
	}
	return out
}

func listedItem(uid uint64, tr Track, attrs []uint32) []byte {
	body := binary.BigEndian.AppendUint64(nil, uid)
	body = append(body, 0x00)
	body = binary.BigEndian.AppendUint16(body, charsetUTF8)
	body = binary.BigEndian.AppendUint16(body, uint16(len(tr.Title)))
	body = append(body, tr.Title...)
	body = append(body, encodeTrack(tr, attrs)...)
	out := binary.BigEndian.AppendUint16([]byte{ItemElement}, uint16(len(body)))
	return append(out, body...)
}

func PlayItem(scope byte, uid uint64, counter uint16) PDU {
	params := binary.BigEndian.AppendUint64([]byte{scope}, uid)
	return PDU{ID: PDUPlayItem, Params: binary.BigEndian.AppendUint16(params, counter)}
}

func (t *Target) play(params []byte) AVC {
	if len(params) < 11 || params[0] != ScopeNowPlaying {
		return PDU{ID: PDUPlayItem, Params: []byte{BrowseBadParameter}}.Frame(Rejected)
	}
	i := binary.BigEndian.Uint64(params[1:])
	if i == 0 || i > uint64(len(t.listing())) || t.Pick == nil {
		return PDU{ID: PDUPlayItem, Params: []byte{BrowseDoesNotExist}}.Frame(Rejected)
	}
	t.Pick(int(i - 1))
	return PDU{ID: PDUPlayItem, Params: []byte{BrowseOK}}.Frame(Accepted)
}

func (t *Target) listChanged(list []string) []Transport {
	if !t.nowPlaying.waiting || slices.Equal(list, t.listed) {
		t.listed = list
		return nil
	}
	t.nowPlaying.waiting, t.listed = false, list
	return []Transport{{Label: t.nowPlaying.label, Type: MessageResponse,
		Payload: PDU{ID: PDURegisterNotification, Params: []byte{EventNowPlaying}}.
			Frame(Changed).Marshal()}}
}
