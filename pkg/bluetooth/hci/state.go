package hci

import (
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

const (
	hciReadLocalName       = 0x0c14
	hciReadAcceptTimeout   = 0x0c15
	hciReadPageTimeout     = 0x0c17
	hciReadScanEnable      = 0x0c19
	hciReadPageActivity    = 0x0c1b
	hciReadInquiryActivity = 0x0c1d
	hciReadClass           = 0x0c23
	hciReadSupervision     = 0x0c36
	hciReadInquiryType     = 0x0c42
	hciReadPageType        = 0x0c46
	hciRoleDiscovery       = 0x0809
	hciReadLinkPolicy      = 0x080e
	hciReadRSSI            = 0x1405
)

const slot = 625 * time.Microsecond

type RadioState struct {
	Address string
	Name    string
	Class   [3]byte

	PageScan, InquiryScan             bool
	PageInterval, PageWindow          time.Duration
	InquiryInterval, InquiryWindow    time.Duration
	PageInterlaced, InquiryInterlaced bool
	PageTimeout, AcceptTimeout        time.Duration
	LinkPolicy                        uint16

	Packet, Buffers, Free       int
	LEPacket, LEBuffers, LEFree int
	Shared                      bool

	Links    []LinkState
	Problems []string
}

type LinkState struct {
	Handle      Handle
	LE          bool
	Held, Share int
	Queued      int
	Central     bool
	RSSI        int
	Supervision time.Duration
}

func (r *Radio) State() (RadioState, error) {
	s, err := r.Line()
	if err != nil {
		return RadioState{}, err
	}
	return s.state(), nil
}

func (s *Session) state() RadioState {
	var st RadioState
	ask := func(what string, opcode uint16, want int, params ...byte) []byte {
		said, err := s.Command(opcode, params...)
		if err == nil && len(said) < want {
			err = errShort
		}
		if err != nil {
			st.Problems = append(st.Problems, fmt.Sprintf("%s: %v", what, err))
			return nil
		}
		return said
	}
	u16 := func(b []byte) int { return int(binary.LittleEndian.Uint16(b)) }

	if b := ask("address", hciReadAddress, 6); b != nil {
		st.Address = fmt.Sprintf(
			"%02X:%02X:%02X:%02X:%02X:%02X",
			b[5],
			b[4],
			b[3],
			b[2],
			b[1],
			b[0],
		)
	}
	if b := ask("name", hciReadLocalName, 1); b != nil {
		st.Name, _, _ = strings.Cut(string(b), "\x00")
	}
	if b := ask("class", hciReadClass, 3); b != nil {
		copy(st.Class[:], b)
	}
	if b := ask("scan enable", hciReadScanEnable, 1); b != nil {
		st.InquiryScan, st.PageScan = b[0]&scanInquiry != 0, b[0]&scanPage != 0
	}
	if b := ask("page scan activity", hciReadPageActivity, 4); b != nil {
		st.PageInterval, st.PageWindow = time.Duration(u16(b))*slot, time.Duration(u16(b[2:]))*slot
	}
	if b := ask("inquiry scan activity", hciReadInquiryActivity, 4); b != nil {
		st.InquiryInterval = time.Duration(u16(b)) * slot
		st.InquiryWindow = time.Duration(u16(b[2:])) * slot
	}
	if b := ask("page scan type", hciReadPageType, 1); b != nil {
		st.PageInterlaced = b[0] == 1
	}
	if b := ask("inquiry scan type", hciReadInquiryType, 1); b != nil {
		st.InquiryInterlaced = b[0] == 1
	}
	if b := ask("page timeout", hciReadPageTimeout, 2); b != nil {
		st.PageTimeout = time.Duration(u16(b)) * slot
	}
	if b := ask("accept timeout", hciReadAcceptTimeout, 2); b != nil {
		st.AcceptTimeout = time.Duration(u16(b)) * slot
	}
	if b := ask("link policy", hciReadLinkPolicy, 2); b != nil {
		st.LinkPolicy = uint16(u16(b))
	}

	s.acl.mu.Lock()
	classic, le, out := s.acl.classic, s.acl.le, s.acl.lanes
	handles := make([]Handle, 0, len(s.acl.links))
	isLE := map[Handle]bool{}
	for h := range s.acl.links {
		handles = append(handles, h)
		isLE[h] = s.acl.isLE[h]
	}
	s.acl.mu.Unlock()

	if classic != nil {
		st.Packet, st.Buffers, st.Free = classic.size, classic.total, classic.available()
		st.LEPacket, st.LEBuffers, st.LEFree = le.size, le.total, le.available()
		st.Shared = le == classic
	}

	for _, h := range handles {
		link := LinkState{Handle: h, LE: isLE[h]}
		pool := classic
		if link.LE {
			pool = le
		}
		if pool != nil {
			link.Held, link.Share = pool.holding(h), pool.shareOf(h)
		}
		if out != nil {
			link.Queued = out.waiting(h)
		}
		handle := binary.LittleEndian.AppendUint16(nil, uint16(h))
		name := fmt.Sprintf("link %#04x", h)
		if b := ask(name+" role", hciRoleDiscovery, 3, handle...); b != nil {
			link.Central = b[2] == 0
		}
		if b := ask(name+" rssi", hciReadRSSI, 3, handle...); b != nil {
			link.RSSI = int(int8(b[2]))
		}
		if !link.LE {
			if b := ask(name+" supervision", hciReadSupervision, 4, handle...); b != nil {
				link.Supervision = time.Duration(u16(b[2:])) * slot
			}
		}
		st.Links = append(st.Links, link)
	}
	return st
}

func (c *credit) shareOf(h Handle) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.share(h)
}
