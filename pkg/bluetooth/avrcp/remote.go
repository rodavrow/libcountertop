package avrcp

import (
	"slices"
	"sync"
	"sync/atomic"
)

type Remote struct {
	Heard func(percent int)

	absolute atomic.Bool

	mu      sync.Mutex
	started bool
	label   byte
	pending map[byte]byte
	sent    int
}

func (r *Remote) Absolute() bool { return r.absolute.Load() }

func (r *Remote) ask(p PDU, code byte) Transport {
	if r.pending == nil {
		r.pending = map[byte]byte{}
	}
	label := r.label
	r.label = (r.label + 1) & 0x0f
	r.pending[label] = p.ID
	return Transport{Label: label, Type: MessageCommand, Payload: p.Frame(code).Marshal()}
}

func (r *Remote) Start() []Transport {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return nil
	}
	r.started = true
	return []Transport{r.ask(GetCapabilities(CapabilityEvents), Status)}
}

func (r *Remote) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.absolute.Store(false)
	r.started, r.label, r.pending, r.sent = false, 0, nil, 0
}

func (r *Remote) Set(percent int) []Transport {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.absolute.Load() || percent == r.sent {
		return nil
	}
	r.sent = percent
	return []Transport{r.ask(SetAbsoluteVolume(Volume(percent)), Control)}
}

func (r *Remote) Receive(m Transport, now func() int) []Transport {
	frame, err := ParseAVC(m.Payload)
	if err != nil || frame.Opcode != OpVendorDependent {
		return nil
	}
	p, err := ParsePDU(frame.Operands)
	if err != nil {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	asked, waiting := r.pending[m.Label]
	if !waiting || asked != p.ID {
		return nil
	}
	if frame.Code != Interim {
		delete(r.pending, m.Label)
	}
	if frame.Code == Rejected || frame.Code == NotImplemented {
		return nil
	}

	switch p.ID {
	case PDUGetCapabilities:
		events, err := ParseCapabilities(p.Params)
		if err != nil || !slices.Contains(events, EventVolume) {
			return nil
		}
		r.absolute.Store(true)
		r.sent = now()
		return []Transport{
			r.ask(RegisterNotification(EventVolume, 0), Notify),
			r.ask(SetAbsoluteVolume(Volume(r.sent)), Control),
		}

	case PDURegisterNotification:
		if len(p.Params) < 2 || p.Params[0] != EventVolume {
			return nil
		}
		if frame.Code != Changed {
			return nil
		}
		if percent := Percent(p.Params[1]); percent != r.sent {
			r.sent = percent
			if r.Heard != nil {
				r.Heard(percent)
			}
		}
		return []Transport{r.ask(RegisterNotification(EventVolume, 0), Notify)}

	case PDUSetAbsoluteVolume:
		if len(p.Params) >= 1 {
			r.sent = Percent(p.Params[0])
		}
	}
	return nil
}
