package castgroups

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

const (
	AudioPort        = 10002
	packetHeaderSize = 16
	packetMarker     = 0x80
	packetType       = 0x81
)

var (
	ErrNotAudio  = errors.New("castgroups: not an audio packet")
	ErrNoKey     = errors.New("castgroups: no key for this stream")
	ErrKeyLength = errors.New("castgroups: stream key is not 16 bytes")
)

type Packet struct {
	Sequence uint16
	Time     uint32
	Stream   uint32
	Frame    uint16
	Payload  []byte
}

func ParsePacket(b []byte) (Packet, error) {
	if len(b) <= packetHeaderSize || b[0] != packetMarker || b[1] != packetType {
		return Packet{}, ErrNotAudio
	}
	return Packet{
		Sequence: binary.BigEndian.Uint16(b[2:]),
		Time:     binary.BigEndian.Uint32(b[4:]),
		Stream:   binary.BigEndian.Uint32(b[8:]),
		Frame:    binary.BigEndian.Uint16(b[12:]),
		Payload:  b[packetHeaderSize:],
	}, nil
}

type streamKey struct {
	stream uint32
	block  cipher.Block
}

type Keys struct {
	mu      sync.Mutex
	current streamKey
	last    streamKey
}

func (k *Keys) Start(s Start) error {
	if len(s.Key) != aes.BlockSize {
		return ErrKeyLength
	}
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return fmt.Errorf("castgroups: %w", err)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.current.block != nil && k.current.stream != s.Stream {
		k.last = k.current
	}
	k.current = streamKey{stream: s.Stream, block: block}
	return nil
}

func (k *Keys) block(stream uint32) cipher.Block {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case k.current.block != nil && k.current.stream == stream:
		return k.current.block
	case k.last.block != nil && k.last.stream == stream:
		return k.last.block
	}
	return nil
}

func (k *Keys) Open(p Packet) ([]byte, error) {
	block := k.block(p.Stream)
	if block == nil {
		return nil, ErrNoKey
	}
	var counter [aes.BlockSize]byte
	binary.LittleEndian.PutUint64(counter[:], uint64(p.Frame))
	out := make([]byte, len(p.Payload))
	cipher.NewCTR(block, counter[:]).XORKeyStream(out, p.Payload)
	return out, nil
}

func Extend(t uint32, near time.Duration) time.Duration {
	us := near / time.Microsecond
	base := us &^ math.MaxUint32
	full := base | time.Duration(t)
	switch {
	case full-us > math.MaxUint32/2:
		full -= math.MaxUint32 + 1
	case us-full > math.MaxUint32/2:
		full += math.MaxUint32 + 1
	}
	return full * time.Microsecond
}
