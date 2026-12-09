package hci

import (
	"fmt"
	"log/slog"
)

// OGF 3: controller and baseband.
const (
	hciWriteLocalName     = 0x0c13
	hciWriteScanEnable    = 0x0c1a
	hciWriteClassOfDevice = 0x0c24
	hciWriteSimplePairing = 0x0c56

	hciWriteInquiryResponse = 0x0c52
	hciWriteEventMask       = 0x0c01
)

const (
	scanOff       = 0x00
	scanInquiry   = 0x01
	scanPage      = 0x02
	scanDiscovery = scanInquiry | scanPage
)

// Audio/video, loudspeaker, audio and rendering services; little endian.
var SpeakerClass = [3]byte{0x14, 0x04, 0x24}

func discoverable(s *Session, name string, on bool) error {
	if !on {
		_, err := s.Command(hciWriteScanEnable, scanOff)
		return err
	}

	if err := prepare(s, name); err != nil {
		return err
	}

	_, err := s.Command(hciWriteScanEnable, scanDiscovery)
	return err
}

func prepare(s *Session, name string) error {
	if _, err := s.Command(hciWriteEventMask, eventMask[:]...); err != nil {
		slog.Warn("the controller would not take an event mask, so pairing may not complete",
			"err", err)
	}

	if _, err := s.Command(hciWriteSimplePairing, 0x01); err != nil {
		return fmt.Errorf("ble: simple pairing: %w", err)
	}

	if _, err := s.Command(hciWriteClassOfDevice, SpeakerClass[:]...); err != nil {
		return fmt.Errorf("ble: the class of device: %w", err)
	}
	if _, err := s.Command(hciWriteLocalName, localName(name)...); err != nil {
		return fmt.Errorf("ble: the name: %w", err)
	}
	if _, err := s.Command(hciWriteInquiryResponse, inquiryResponse(name)...); err != nil {
		return fmt.Errorf("ble: the inquiry response: %w", err)
	}
	return nil
}

const (
	responseBytes = 240
	eirShortName  = 0x08
	eirFullName   = 0x09
	fecRequired   = 0x01
)

// FEC required, then 240 bytes of length-type-data structures, zero padded.
func inquiryResponse(name string) []byte {
	out := make([]byte, 1+responseBytes)
	out[0] = fecRequired
	kind, room := byte(eirFullName), responseBytes-2
	if len(name) > room {
		kind, name = eirShortName, cutUTF8(name, room)
	}
	out[1], out[2] = byte(1+len(name)), kind
	copy(out[3:], name)
	return out
}

func cutUTF8(s string, most int) string {
	cut := 0
	for i := range s {
		if i > most {
			break
		}
		cut = i
	}
	if len(s) <= most {
		return s
	}
	return s[:cut]
}

// The top two bits are reserved.
var eventMask = [8]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x3f}

const nameBytes = 248

// 248 bytes of UTF-8, zero padded.
func localName(name string) []byte {
	out := make([]byte, nameBytes)

	if len(name) <= nameBytes {
		copy(out, name)
		return out
	}

	cut := 0
	for i := range name {
		if i > nameBytes {
			break
		}
		cut = i
	}
	copy(out, name[:cut])
	return out
}

func (r *Radio) Buffers() (size, total int, err error) {
	s, err := r.Line()
	if err != nil {
		return 0, 0, err
	}

	said, err := s.Command(hciReadBufferSize)
	if err != nil {
		return 0, 0, err
	}
	return parseBufferSize(said)
}

const hciReadAddress = 0x1009

func (r *Radio) Address() ([6]byte, error) {
	var none [6]byte

	s, err := r.Line()
	if err != nil {
		return none, err
	}

	said, err := s.Command(hciReadAddress)
	if err != nil {
		return none, err
	}
	if len(said) < 6 {
		return none, fmt.Errorf("ble: an address of %d bytes", len(said))
	}

	// HCI addresses are little endian.
	copy(none[:], said[:6])
	for i, j := 0, 5; i < j; i, j = i+1, j-1 {
		none[i], none[j] = none[j], none[i]
	}
	return none, nil
}
