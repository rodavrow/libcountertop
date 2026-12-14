package castgroups

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

func sealFrame(
	t *testing.T,
	key []byte,
	stream uint32,
	seq, frame uint16,
	at uint32,
	opusFrame []byte,
) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, 16)
	iv[0], iv[1] = byte(frame), byte(frame>>8)
	sealed := make([]byte, len(opusFrame))
	cipher.NewCTR(block, iv).XORKeyStream(sealed, opusFrame)
	p := []byte{0x80, 0x81}
	p = binary.BigEndian.AppendUint16(p, seq)
	p = binary.BigEndian.AppendUint32(p, at)
	p = binary.BigEndian.AppendUint32(p, stream)
	p = binary.BigEndian.AppendUint16(p, frame)
	p = append(p, 0, 0)
	return append(p, sealed...)
}

var (
	keyA      = []byte("0123456789abcdef")
	keyB      = []byte("fedcba9876543210")
	opusFrame = []byte{
		0xfc,
		0x01,
		0x02,
		0x03,
		0x04,
		0x05,
		0x06,
		0x07,
		0x08,
		0x09,
		0x0a,
		0x0b,
		0x0c,
		0x0d,
		0x0e,
		0x0f,
		0x10,
		0x11,
	}
)

func TestThePacketHeaderIsRead(t *testing.T) {
	p, err := ParsePacket(sealFrame(t, keyA, 20, 0x02d0, 0x02d1, 0xec4cd59d, opusFrame))
	if err != nil {
		t.Fatal(err)
	}
	if p.Sequence != 0x02d0 || p.Frame != 0x02d1 || p.Stream != 20 || p.Time != 0xec4cd59d {
		t.Errorf("header %+v", p)
	}
	if len(p.Payload) != len(opusFrame) {
		t.Errorf("payload %d bytes", len(p.Payload))
	}
}

func TestOtherPacketsAreNotAudio(t *testing.T) {
	for _, b := range [][]byte{nil, make([]byte, 16), append([]byte{0x80, 0x60}, make([]byte, 20)...)} {
		if _, err := ParsePacket(b); !errors.Is(err, ErrNotAudio) {
			t.Errorf("%x: %v", b, err)
		}
	}
}

func TestAFrameOpensWithItsStreamKey(t *testing.T) {
	var k Keys
	if err := k.Start(Start{Stream: 20, Key: keyA}); err != nil {
		t.Fatal(err)
	}
	for _, frame := range []uint16{0, 1, 0x02d1, 0xffff} {
		p, _ := ParsePacket(sealFrame(t, keyA, 20, frame-1, frame, 0, opusFrame))
		got, err := k.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, opusFrame) {
			t.Errorf("frame %d: %x", frame, got)
		}
	}
}

func TestANewStreamBringsItsOwnKey(t *testing.T) {
	var k Keys
	_ = k.Start(Start{Stream: 20, Key: keyA})
	_ = k.Start(Start{Stream: 21, Key: keyB})
	late, _ := ParsePacket(sealFrame(t, keyA, 20, 5, 6, 0, opusFrame))
	fresh, _ := ParsePacket(sealFrame(t, keyB, 21, 0, 1, 0, opusFrame))
	for _, p := range []Packet{late, fresh} {
		got, err := k.Open(p)
		if err != nil || !bytes.Equal(got, opusFrame) {
			t.Errorf("stream %d: %x %v", p.Stream, got, err)
		}
	}
	_ = k.Start(Start{Stream: 22, Key: keyA})
	if _, err := k.Open(late); !errors.Is(err, ErrNoKey) {
		t.Errorf("stream two starts back still open: %v", err)
	}
}

func TestAStreamWithoutAKeyIsRefused(t *testing.T) {
	var k Keys
	p, _ := ParsePacket(sealFrame(t, keyA, 20, 0, 1, 0, opusFrame))
	if _, err := k.Open(p); !errors.Is(err, ErrNoKey) {
		t.Errorf("err %v", err)
	}
	if err := k.Start(Start{Stream: 1, Key: []byte("short")}); !errors.Is(err, ErrKeyLength) {
		t.Errorf("short key: %v", err)
	}
}

func TestTimestampsExtendToTheNearestLeaderTime(t *testing.T) {
	wrap := time.Duration(1<<32) * time.Microsecond
	cases := []struct {
		name string
		ts   uint32
		near time.Duration
		want time.Duration
	}{
		{
			"same epoch",
			687120637,
			11*wrap + 681904313*time.Microsecond,
			11*wrap + 687120637*time.Microsecond,
		},
		{
			"ahead across a wrap",
			1000,
			11*wrap + (1<<32-5_000_000)*time.Microsecond,
			12*wrap + 1000*time.Microsecond,
		},
		{
			"behind across a wrap",
			1<<32 - 1000,
			12*wrap + 2000*time.Microsecond,
			11*wrap + (1<<32-1000)*time.Microsecond,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Extend(tc.ts, tc.near); got != tc.want {
				t.Errorf("got %v want %v", got, tc.want)
			}
		})
	}
}
