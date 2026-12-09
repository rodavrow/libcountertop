package hci

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
)

const (
	hciInquiry          = 0x0401
	hciInquiryCancel    = 0x0402
	hciWriteInquiryMode = 0x0c45
)

const (
	eventInquiryComplete = 0x01
	eventInquiryResult   = 0x02
	eventInquiryRSSI     = 0x22
	eventInquiryExtended = 0x2f
)

const inquiryExtended = 0x02

// The General Inquiry Access Code, 0x9e8b33, little endian.
var generalInquiry = [3]byte{0x33, 0x8b, 0x9e}

const (
	inquiryUnit    = 1280 * time.Millisecond
	inquiryLongest = 0x30
)

type Found struct {
	Address pair.Addr
	Class   [3]byte
	RSSI    int8
	Name    string

	scanMode byte
	clock    [2]byte
}

// Major device class 0x04 is audio/video.
func (f Found) Audio() bool { return f.Class[1]&0x1f == 0x04 }

func inquiryWants(g packet) bool {
	if g.kind != typeEvent {
		return false
	}
	switch g.event.Code {
	case eventInquiryComplete, eventInquiryResult, eventInquiryRSSI, eventInquiryExtended:
		return true
	}
	return false
}

func Inquire(ctx context.Context, s *Session, within time.Duration, found func(Found)) error {
	if _, err := s.Command(hciWriteEventMask, eventMask[:]...); err != nil {
		return fmt.Errorf("ble: the event mask: %w", err)
	}
	if _, err := s.Command(hciWriteInquiryMode, inquiryExtended); err != nil {
		return fmt.Errorf("ble: the inquiry mode: %w", err)
	}

	got, release := s.Take(inquiryWants)
	defer release()

	length := byte(min(max(within/inquiryUnit, 1), inquiryLongest))
	err := s.Start(hciInquiry, generalInquiry[0], generalInquiry[1], generalInquiry[2], length, 0)
	if err != nil {
		return fmt.Errorf("ble: inquiry: %w", err)
	}

	seen := map[pair.Addr]Found{}
	late := time.After(time.Duration(length)*inquiryUnit + answers)
	for {
		select {
		case <-ctx.Done():
			_, _ = s.Command(hciInquiryCancel)
			return nil
		case <-late:
			_, _ = s.Command(hciInquiryCancel)
			return fmt.Errorf("ble: inquiry never reported finishing")
		case g, ok := <-got:
			if !ok {
				return fmt.Errorf("ble: inquiry: %w", s.Err())
			}
			if g.event.Code == eventInquiryComplete {
				if len(g.event.Params) > 0 && g.event.Params[0] != 0 {
					return fmt.Errorf("ble: inquiry: %w", Status(g.event.Params[0]))
				}
				release()
				askNames(ctx, s, unnamed(seen), found)
				return nil
			}
			for _, f := range parseInquiry(g.event) {
				if was, ok := seen[f.Address]; ok && f.Name == "" {
					f.Name = was.Name
				}
				seen[f.Address] = f
				found(f)
			}
		}
	}
}

func unnamed(seen map[pair.Addr]Found) []Found {
	var out []Found
	for _, f := range seen {
		if f.Name == "" {
			out = append(out, f)
		}
	}
	return out
}

const clockValid = 0x80

// The spec's default page timeout is 0x2000 slots of 0.625 ms.
const pageTimeout = 5120 * time.Millisecond

func nameRequest(f Found) []byte {
	params := append([]byte(nil), f.Address[:]...)
	return append(params, f.scanMode, 0x00, f.clock[0], f.clock[1]|clockValid)
}

func askNames(ctx context.Context, s *Session, unnamed []Found, found func(Found)) {
	if len(unnamed) == 0 {
		return
	}
	asked := map[pair.Addr]bool{}
	for _, f := range unnamed {
		asked[f.Address] = true
	}
	got, release := s.Take(func(g packet) bool {
		if g.kind != typeEvent || g.event.Code != pair.EventRemoteName || len(g.event.Params) < 7 {
			return false
		}
		a, _ := pair.ParseAddr(g.event.Params[1:])
		return asked[a]
	})
	defer release()

	for _, f := range unnamed {
		if err := s.Start(pair.OpRemoteName, nameRequest(f)...); err != nil {
			continue
		}
		wait := time.NewTimer(pageTimeout + answers)
		select {
		case <-ctx.Done():
			wait.Stop()
			return
		case <-wait.C:
		case g, ok := <-got:
			wait.Stop()
			if !ok {
				return
			}
			if _, name, err := pair.ParseRemoteName(g.event.Params); err == nil && name != "" {
				f.Name = name
				found(f)
			}
		}
	}
}

func parseInquiry(e event) []Found {
	p := e.Params
	if len(p) < 1 {
		return nil
	}
	n := int(p[0])
	p = p[1:]

	switch e.Code {
	case eventInquiryResult:
		// Arrays of address, scan repetition mode, two reserved, class, clock offset.
		if len(p) < 14*n {
			return nil
		}
		out := make([]Found, n)
		for i := range n {
			copy(out[i].Address[:], p[6*i:])
			out[i].scanMode = p[6*n+i]
			copy(out[i].Class[:], p[9*n+3*i:])
			copy(out[i].clock[:], p[12*n+2*i:])
		}
		return out

	case eventInquiryRSSI:
		// Arrays of address, scan repetition mode, reserved, class, clock offset, RSSI.
		if len(p) < 14*n {
			return nil
		}
		out := make([]Found, n)
		for i := range n {
			copy(out[i].Address[:], p[6*i:])
			out[i].scanMode = p[6*n+i]
			copy(out[i].Class[:], p[8*n+3*i:])
			copy(out[i].clock[:], p[11*n+2*i:])
			out[i].RSSI = int8(p[13*n+i])
		}
		return out

	case eventInquiryExtended:
		if n != 1 || len(p) < 14 {
			return nil
		}
		f := Found{RSSI: int8(p[13]), scanMode: p[6]}
		copy(f.Address[:], p)
		copy(f.Class[:], p[8:])
		copy(f.clock[:], p[11:13])
		f.Name = eirName(p[14:])
		return []Found{f}
	}
	return nil
}

// Each structure is a length, a type and length-1 bytes; 0x08 short name, 0x09 complete name.
func eirName(eir []byte) string {
	var short string
	for len(eir) > 1 {
		n := int(eir[0])
		if n == 0 || len(eir) < 1+n {
			break
		}
		kind, data := eir[1], eir[2:1+n]
		switch kind {
		case 0x09:
			return string(bytes.TrimRight(data, "\x00"))
		case 0x08:
			short = string(bytes.TrimRight(data, "\x00"))
		}
		eir = eir[1+n:]
	}
	return short
}

func (r *Radio) Inquire(ctx context.Context, within time.Duration, found func(Found)) error {
	s, err := r.Line()
	if err != nil {
		return err
	}
	return Inquire(ctx, s, within, found)
}

func (r *Radio) Held(handle uint16) (fragments, size int) {
	s, err := r.Line()
	if err != nil {
		return 0, 0
	}
	return s.Held(Handle(handle))
}

func (r *Radio) Issue(c pair.Command) error {
	s, err := r.Line()
	if err != nil {
		return err
	}
	return s.Start(c.Opcode, c.Params...)
}
