package ccs

import "google.golang.org/protobuf/encoding/protowire"

const refreshConfig = "type.googleapis.com/home.hds.proto.device.config.RefreshConfigRequest"

// hdsMessage is the hds::GcmMessage an HDS_MESSAGE push carries in its raw data.
type hdsMessage struct {
	Type      string
	RequestID string
	ReplyURL  string
}

func parseHDS(b []byte) (hdsMessage, bool) {
	var h hdsMessage
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return h, false
		}
		b = b[n:]
		if typ != protowire.BytesType {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return h, false
			}
			b = b[m:]
			continue
		}
		v, m := protowire.ConsumeBytes(b)
		if m < 0 {
			return h, false
		}
		b = b[m:]
		switch num {
		case 1:
			h.Type = string(v)
		case 3:
			h.RequestID = string(v)
		case 4:
			h.ReplyURL = string(v)
		}
	}
	return h, h.Type != ""
}
