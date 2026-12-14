package ccs

import "google.golang.org/protobuf/encoding/protowire"

const (
	mcsAckEvery     = 10
	mcsStreamAckExt = 13
	mcsIqSet        = 1
)

// mcsStream counts MCS packets each way and the persistent ids each sent packet acknowledged.
type mcsStream struct {
	in      int
	out     int
	unacked []string
	acked   map[int][]string
}

func (s *mcsStream) receive(last int, id string) []string {
	s.in++
	if id != "" {
		s.unacked = append(s.unacked, id)
	}
	var confirmed []string
	for n, ids := range s.acked {
		if n <= last {
			confirmed = append(confirmed, ids...)
			delete(s.acked, n)
		}
	}
	return confirmed
}

func (s *mcsStream) send() int {
	s.out++
	if len(s.unacked) > 0 {
		s.acked[s.out] = s.unacked
		s.unacked = nil
	}
	return s.in
}

func heartbeat(last int) []byte {
	var b []byte
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(last))
}

func streamAck(last int) []byte {
	var ext []byte
	ext = protowire.AppendTag(ext, 1, protowire.VarintType)
	ext = protowire.AppendVarint(ext, mcsStreamAckExt)
	ext = protowire.AppendTag(ext, 2, protowire.BytesType)
	ext = protowire.AppendBytes(ext, nil)
	var b []byte
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, mcsIqSet)
	b = protowire.AppendTag(b, 3, protowire.BytesType)
	b = protowire.AppendString(b, "")
	b = protowire.AppendTag(b, 7, protowire.BytesType)
	b = protowire.AppendBytes(b, ext)
	b = protowire.AppendTag(b, 10, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(last))
}

func lastStreamID(tag byte, msg []byte) int {
	var num protowire.Number
	switch tag {
	case 0, 1:
		num = 2
	case 3:
		num = 6
	case 7:
		num = 10
	case 8:
		num = 11
	default:
		return 0
	}
	v, _ := varintField(msg, num)
	return int(v)
}

func persistentID(tag byte, msg []byte) string {
	switch tag {
	case 7:
		return stringField(msg, 8)
	case 8:
		return stringField(msg, 9)
	}
	return ""
}

func immediateAck(msg []byte) bool {
	v, ok := varintField(msg, 24)
	return ok && v != 0
}

func varintField(b []byte, want protowire.Number) (uint64, bool) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return 0, false
		}
		b = b[n:]
		if num == want && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			return v, m >= 0
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return 0, false
		}
		b = b[m:]
	}
	return 0, false
}

func stringField(b []byte, want protowire.Number) string {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return ""
		}
		b = b[n:]
		if num == want && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ""
			}
			return string(v)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return ""
		}
		b = b[m:]
	}
	return ""
}
