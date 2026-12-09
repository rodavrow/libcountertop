package hci

import (
	"encoding/binary"
	"testing"
	"time"
)

func answering(replies map[uint16][]byte) func(uint16) (packet, bool) {
	return func(op uint16) (packet, bool) {
		params := binary.LittleEndian.AppendUint16([]byte{0x01}, op)
		reply, ok := replies[op]
		if !ok {
			return eventPacket(eventCommandComplete, append(params, 0x01)...), true
		}
		return eventPacket(eventCommandComplete, append(append(params, 0x00), reply...)...), true
	}
}

func TestTheRadioStateReadsWhatTheControllerSays(t *testing.T) {
	s := newSession(&script{answer: answering(map[uint16][]byte{
		hciReadAddress:      {0xee, 0xe4, 0xcd, 0x49, 0x30, 0x80},
		hciReadLocalName:    append([]byte("pengu"), make([]byte, 243)...),
		hciReadScanEnable:   {scanInquiry},
		hciReadPageActivity: {0x00, 0x08, 0x12, 0x00},
		hciReadPageType:     {0x01},
		hciReadPageTimeout:  {0x00, 0x20},
		hciRoleDiscovery:    {0x02, 0x00, 0x01},
		hciReadRSSI:         {0x02, 0x00, 0xc4},
	})})
	go s.serve(t.Context())

	pool, _ := newCredit(1021, 8)
	s.acl.classic, s.acl.le = pool, pool
	s.linked(2)

	st := s.state()
	if st.Address != "80:30:49:CD:E4:EE" || st.Name != "pengu" {
		t.Errorf("address %q name %q", st.Address, st.Name)
	}
	if st.PageScan || !st.InquiryScan {
		t.Errorf("page scan %v, inquiry scan %v, want only inquiry", st.PageScan, st.InquiryScan)
	}
	if st.PageInterval != 1280*time.Millisecond || st.PageWindow != 11250*time.Microsecond ||
		!st.PageInterlaced || st.PageTimeout != 5120*time.Millisecond {
		t.Errorf("page every %v for %v, interlaced %v, timeout %v",
			st.PageInterval, st.PageWindow, st.PageInterlaced, st.PageTimeout)
	}
	if len(st.Links) != 1 || st.Links[0].Central || st.Links[0].RSSI != -60 ||
		st.Links[0].Share != 8 {
		t.Errorf("links %+v", st.Links)
	}
	if len(st.Problems) == 0 {
		t.Error("the reads the controller refused were not reported")
	}
}
