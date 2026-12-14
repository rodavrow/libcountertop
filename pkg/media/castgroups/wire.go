package castgroups

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// Field numbers of chromecast.multizone.control.Generic in the cast shell 1.56 parser.
const (
	fieldHello        = 1
	fieldLaunch       = 2
	fieldUnlaunch     = 3
	fieldStart        = 4
	fieldStop         = 5
	fieldPause        = 6
	fieldResume       = 7
	fieldMedia        = 8
	fieldVolume       = 10
	fieldMuted        = 11
	fieldStreamVolume = 17
	fieldNamespace    = 18
	fieldConnect      = 25
	fieldCommonTime   = 27
)

const maxFrame = math.MaxUint16

var ErrFrameTooLarge = errors.New("castgroups: frame larger than 65535 bytes")

type Hello struct {
	Group        string
	AudioPort    int
	Name         string
	UDN          string
	Volume       float32
	Muted        bool
	Capabilities int32
	CloudID      string
	TimeSyncPort int
}

type Connect struct {
	Group          string
	LeaderTimeSync bool
}

type Launch struct {
	App     string
	AppID   string
	Session string
}

type Start struct {
	Stream     uint32
	SampleRate int
	Codec      []byte
	Key        []byte
	Volume     float32
	Origin     time.Duration
}

type Resume struct {
	Paused time.Duration
	First  uint16
}

type Volume struct {
	Level float32
	Muted bool
}

type Namespace struct {
	Namespace string
	JSON      string
}

type CommonTime struct {
	Clock  time.Duration
	Master string
}

type (
	Stop  struct{}
	Pause struct{}
)

type Control struct {
	Hello        *Hello
	Connect      *Connect
	Launch       *Launch
	Unlaunch     *Unlaunch
	Start        *Start
	Stop         *Stop
	Pause        *Pause
	Resume       *Resume
	Media        []string
	Volume       *Volume
	Muted        *bool
	StreamVolume *float32
	Namespace    []Namespace
	CommonTime   *CommonTime
}

func WriteFrame(w io.Writer, body []byte) error {
	if len(body) > maxFrame {
		return ErrFrameTooLarge
	}
	frame := binary.BigEndian.AppendUint16(make([]byte, 0, 2+len(body)), uint16(len(body)))
	_, err := w.Write(append(frame, body...))
	return err
}

func ReadFrame(r io.Reader) ([]byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	body := make([]byte, binary.BigEndian.Uint16(head[:]))
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, fmt.Errorf("castgroups: short frame: %w", err)
	}
	return body, nil
}

func (h Hello) Marshal() []byte {
	var b []byte
	b = appendString(b, 1, h.Group)
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(h.AudioPort))
	b = appendString(b, 3, h.Name)
	b = appendString(b, 4, h.UDN)
	b = protowire.AppendTag(b, 5, protowire.Fixed32Type)
	b = protowire.AppendFixed32(b, math.Float32bits(h.Volume))
	b = protowire.AppendTag(b, 6, protowire.VarintType)
	b = protowire.AppendVarint(b, protowire.EncodeBool(h.Muted))
	if h.Capabilities != 0 {
		b = protowire.AppendTag(b, 7, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(h.Capabilities))
	}
	b = appendString(b, 8, h.CloudID)
	if h.TimeSyncPort != 0 {
		b = protowire.AppendTag(b, 11, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(h.TimeSyncPort))
	}
	return appendBytes(nil, fieldHello, b)
}

type MediaMessage struct {
	JSON   string
	Sender string
}

func (m MediaMessage) Marshal() []byte {
	b := appendString(nil, 1, m.JSON)
	b = appendString(b, 2, m.Sender)
	return appendBytes(nil, fieldMedia, b)
}

type Unlaunch struct {
	Group  string
	Reason int
}

func (u Unlaunch) Marshal() []byte {
	return appendBytes(nil, fieldUnlaunch, appendString(nil, 1, u.Group))
}

func (v Volume) Marshal() []byte {
	b := protowire.AppendTag(nil, 1, protowire.Fixed32Type)
	b = protowire.AppendFixed32(b, math.Float32bits(v.Level))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, protowire.EncodeBool(v.Muted))
	return appendBytes(nil, fieldVolume, b)
}

func (c Connect) Marshal() []byte {
	b := appendString(nil, 1, c.Group)
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, protowire.EncodeBool(c.LeaderTimeSync))
	return appendBytes(nil, fieldConnect, b)
}

func parseConnect(b []byte) (*Connect, error) {
	var c Connect
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 1:
			c.Group = string(f.bytes)
		case 3:
			c.LeaderTimeSync = protowire.DecodeBool(f.varint)
		}
		return nil
	})
	return &c, err
}

func ParseControl(b []byte) (Control, error) {
	var c Control
	err := walk(b, func(num protowire.Number, f field) error {
		var err error
		switch num {
		case fieldLaunch:
			c.Launch, err = parseLaunch(f.bytes)
		case fieldUnlaunch:
			c.Unlaunch, err = parseUnlaunch(f.bytes)
		case fieldStart:
			c.Start, err = parseStart(f.bytes)
		case fieldStop:
			c.Stop = &Stop{}
		case fieldPause:
			c.Pause = &Pause{}
		case fieldResume:
			c.Resume, err = parseResume(f.bytes)
		case fieldMedia:
			var m string
			m, err = parseMedia(f.bytes)
			c.Media = append(c.Media, m)
		case fieldVolume:
			c.Volume, err = parseVolume(f.bytes)
		case fieldMuted:
			c.Muted, err = parseMuted(f.bytes)
		case fieldStreamVolume:
			c.StreamVolume, err = parseStreamVolume(f.bytes)
		case fieldNamespace:
			var n Namespace
			n, err = parseNamespace(f.bytes)
			c.Namespace = append(c.Namespace, n)
		case fieldConnect:
			c.Connect, err = parseConnect(f.bytes)
		case fieldCommonTime:
			c.CommonTime, err = parseCommonTime(f.bytes)
		}
		return err
	})
	return c, err
}

func parseLaunch(b []byte) (*Launch, error) {
	var l Launch
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 1:
			l.App = string(f.bytes)
		case 4:
			l.AppID = string(f.bytes)
		case 5:
			l.Session = string(f.bytes)
		}
		return nil
	})
	return &l, err
}

func parseUnlaunch(b []byte) (*Unlaunch, error) {
	var u Unlaunch
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 1:
			u.Group = string(f.bytes)
		case 3:
			u.Reason = int(f.varint)
		}
		return nil
	})
	return &u, err
}

func parseStart(b []byte) (*Start, error) {
	var s Start
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 1:
			s.Stream = uint32(f.varint)
		case 6:
			s.SampleRate = int(f.varint)
		case 7:
			s.Codec = f.bytes
		case 10:
			s.Key = f.bytes
		case 12:
			s.Volume = math.Float32frombits(uint32(f.fixed))
		case 15:
			s.Origin = time.Duration(f.varint) * time.Microsecond
		}
		return nil
	})
	return &s, err
}

func parseResume(b []byte) (*Resume, error) {
	var r Resume
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 2:
			r.Paused = time.Duration(f.varint) * time.Microsecond
		case 3:
			r.First = uint16(f.varint)
		}
		return nil
	})
	return &r, err
}

func parseMedia(b []byte) (string, error) {
	var m string
	err := walk(b, func(num protowire.Number, f field) error {
		if num == 1 {
			m = string(f.bytes)
		}
		return nil
	})
	return m, err
}

func parseVolume(b []byte) (*Volume, error) {
	var v Volume
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 1:
			v.Level = math.Float32frombits(uint32(f.fixed))
		case 2:
			v.Muted = protowire.DecodeBool(f.varint)
		}
		return nil
	})
	return &v, err
}

func parseMuted(b []byte) (*bool, error) {
	var m bool
	err := walk(b, func(num protowire.Number, f field) error {
		if num == 1 {
			m = protowire.DecodeBool(f.varint)
		}
		return nil
	})
	return &m, err
}

func parseStreamVolume(b []byte) (*float32, error) {
	var v float32
	err := walk(b, func(num protowire.Number, f field) error {
		if num == 1 {
			v = math.Float32frombits(uint32(f.fixed))
		}
		return nil
	})
	return &v, err
}

func parseNamespace(b []byte) (Namespace, error) {
	var n Namespace
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 2:
			n.Namespace = string(f.bytes)
		case 3:
			n.JSON = string(f.bytes)
		}
		return nil
	})
	return n, err
}

func parseCommonTime(b []byte) (*CommonTime, error) {
	var t CommonTime
	err := walk(b, func(num protowire.Number, f field) error {
		switch num {
		case 1:
			t.Clock = time.Duration(f.varint) * time.Microsecond
		case 3:
			t.Master = string(f.bytes)
		}
		return nil
	})
	return &t, err
}

type field struct {
	varint uint64
	fixed  uint64
	bytes  []byte
}

func walk(b []byte, each func(protowire.Number, field) error) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return fmt.Errorf("castgroups: %w", protowire.ParseError(n))
		}
		b = b[n:]
		var f field
		switch typ {
		case protowire.VarintType:
			f.varint, n = protowire.ConsumeVarint(b)
		case protowire.Fixed32Type:
			var v uint32
			v, n = protowire.ConsumeFixed32(b)
			f.fixed = uint64(v)
		case protowire.Fixed64Type:
			f.fixed, n = protowire.ConsumeFixed64(b)
		case protowire.BytesType:
			f.bytes, n = protowire.ConsumeBytes(b)
		default:
			n = protowire.ConsumeFieldValue(num, typ, b)
		}
		if n < 0 {
			return fmt.Errorf("castgroups: field %d: %w", num, protowire.ParseError(n))
		}
		b = b[n:]
		if err := each(num, f); err != nil {
			return err
		}
	}
	return nil
}

func appendString(b []byte, num protowire.Number, s string) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendString(b, s)
}

func appendBytes(b []byte, num protowire.Number, v []byte) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, v)
}
