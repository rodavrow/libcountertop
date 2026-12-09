package obex

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// AVRCP's cover art UUID, not a BIP one.
var CoverArtTarget = []byte{
	0x71, 0x63, 0xdd, 0x54, 0x4a, 0x7e, 0x11, 0xe2,
	0xb4, 0x7c, 0x00, 0x50, 0xc2, 0x49, 0x00, 0x48,
}

// Null terminated; BIP fixes the thumbnail at 200x200 JPEG.
const (
	TypeThumbnail  = "x-bt/img-thm"
	TypeImage      = "x-bt/img-img"
	TypeProperties = "x-bt/img-properties"
)

const HeaderImgHandle = 0x30

const ThumbnailSide = 200

func Thumbnail(connection uint32, handle string) Packet {
	return Get(connection,
		Bytes(HeaderType, terminated(TypeThumbnail)),
		Text(HeaderImgHandle, handle),
	)
}

// ASCII with a trailing zero.
func terminated(s string) []byte { return append([]byte(s), 0) }

func (h Header) Text() string {
	v := h.Value
	units := make([]uint16, 0, len(v)/2)
	for i := 0; i+1 < len(v); i += 2 {
		if u := binary.BigEndian.Uint16(v[i:]); u != 0 {
			units = append(units, u)
		}
	}
	return string(utf16.Decode(units))
}

type Responder struct {
	Image func(handle string) (image []byte, known bool)

	connection uint32
	open       bool
	mtu        int
	rest       []byte
	waiting    *asked
}

type asked struct{ kind, handle string }

func (r *Responder) Open() bool { return r.open }

func (r *Responder) Reset() {
	r.open, r.mtu, r.rest, r.waiting = false, 0, nil, nil
}

func (r *Responder) Ready() []byte {
	if r.waiting == nil {
		return nil
	}
	var image []byte
	known := false
	if r.Image != nil {
		image, known = r.Image(r.waiting.handle)
	}
	if known && image == nil {
		return nil
	}
	w := r.waiting
	r.waiting = nil
	if r.rest = r.serve(w.kind, w.handle, image); r.rest == nil {
		return Packet{Code: NotFound}.Marshal()
	}
	return r.next()
}

func (r *Responder) Answer(request []byte, room int) []byte {
	p, err := ParseAnswer(request, len(request) > 0 && connects(request[0]))
	if err != nil {
		return Packet{Code: BadRequest}.Marshal()
	}
	switch p.Code {
	case OpConnect:
		target, _ := Find(p.Headers, HeaderTarget)
		if !bytes.Equal(target.Value, CoverArtTarget) {
			return Packet{Code: NotFound}.Marshal()
		}
		r.connection++
		r.open, r.rest = true, nil
		r.mtu = min(int(p.MTU), room)
		return Packet{
			Code:    OK,
			Version: Version,
			MTU:     uint16(room),
			Headers: []Header{
				Uint32(HeaderConnection, r.connection),
				Bytes(HeaderWho, CoverArtTarget),
			},
		}.Marshal()

	case OpDisconnect:
		r.Reset()
		return Packet{Code: OK}.Marshal()

	case OpAbort:
		r.rest, r.waiting = nil, nil
		return Packet{Code: OK}.Marshal()

	case OpGet, OpGet | Final:
		if !r.open {
			return Packet{Code: BadRequest}.Marshal()
		}
		if kind, ok := Find(p.Headers, HeaderType); ok {
			handle, _ := Find(p.Headers, HeaderImgHandle)
			r.waiting = &asked{kind: strings.TrimRight(string(kind.Value), "\x00"),
				handle: handle.Text()}
			return r.Ready()
		}
		return r.next()
	}
	return Packet{Code: Unsupported}.Marshal()
}

func (r *Responder) serve(kind, handle string, image []byte) []byte {
	if image == nil {
		return nil
	}
	switch kind {
	case TypeThumbnail, TypeImage:
		return image
	case TypeProperties:
		return fmt.Appendf(nil,
			"<image-properties version=\"1.0\" handle=\"%s\">\n"+
				"<native encoding=\"JPEG\" pixel=\"%d*%d\" size=\"%d\"/>\n"+
				"</image-properties>\n",
			handle, ThumbnailSide, ThumbnailSide, len(image))
	}
	return nil
}

func (r *Responder) next() []byte {
	room := max(r.mtu-packetHeader-3, 1)
	chunk := r.rest[:min(len(r.rest), room)]
	r.rest = r.rest[len(chunk):]
	if len(r.rest) > 0 {
		return Packet{Code: Continue, Headers: []Header{Bytes(HeaderBody, chunk)}}.Marshal()
	}
	r.rest = nil
	return Packet{Code: OK, Headers: []Header{Bytes(HeaderEndOfBody, chunk)}}.Marshal()
}
