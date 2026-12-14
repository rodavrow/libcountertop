package bt

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/avdtp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/l2cap"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/sbc"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/sdp"
)

type far interface {
	Receive(l2cap.Frame) ([]l2cap.Frame, error)
}

func pump(t *testing.T, source *Source, sink far, first []l2cap.Frame) {
	t.Helper()

	type hop struct {
		to    far
		frame l2cap.Frame
	}
	var queue []hop
	for _, f := range first {
		queue = append(queue, hop{sink, f})
	}

	for steps := 0; len(queue) > 0; steps++ {
		if steps > 200 {
			t.Fatal("the two ends never went quiet")
		}
		h := queue[0]
		queue = queue[1:]

		wired, err := l2cap.ParseFrame(h.frame.Marshal())
		if err != nil {
			t.Fatalf("a frame did not parse: %v", err)
		}
		out, err := h.to.Receive(wired)
		if err != nil {
			t.Fatalf("a frame on channel %#x was refused: %v", wired.CID, err)
		}

		back := far(source)
		if h.to == far(source) {
			back = sink
		}
		for _, f := range out {
			queue = append(queue, hop{back, f})
		}
	}
}

func TestTheSourceStartsAStreamOnASink(t *testing.T) {
	sink := NewSink("Speaker", l2cap.MTUDefault)
	var heard *avdtp.Endpoint
	sink.Started = func(e *avdtp.Endpoint) { heard = e }

	source := NewSource()
	var started bool
	source.Started = func(*avdtp.Endpoint) { started = true }

	first, err := source.Begin()
	if err != nil {
		t.Fatal(err)
	}
	pump(t, source, sink, first)
	if source.Stage() != Suspended || started || heard != nil {
		t.Fatalf("the source started a stream nobody asked for: stage %v", source.Stage())
	}

	start, err := source.Resume()
	if err != nil {
		t.Fatal(err)
	}
	pump(t, source, sink, start)

	if source.Stage() != Streaming || !started {
		t.Fatalf("the source stopped at %v", source.Stage())
	}
	if heard == nil || heard.State != avdtp.Streaming {
		t.Fatal("the sink never saw the stream start")
	}

	codec, ok := heard.Codec()
	if !ok || codec != source.Codec() {
		t.Errorf("the sink took %+v, the source chose %+v", codec, source.Codec())
	}
	if rate, _ := codec.Rate(); rate != 48000 || codec.Channels != avdtp.ChannelJointStereo {
		t.Errorf("chose %d Hz, channel mode %#x", rate, codec.Channels)
	}
	if !source.opened(source.transport) {
		t.Error("no media channel was opened")
	}

	h, err := Header(source.Codec())
	if err != nil {
		t.Fatal(err)
	}
	enc, err := sbc.NewEncoder(h)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := enc.Encode(make([]int16, h.Samples()*h.Channels()))
	if err != nil {
		t.Fatal(err)
	}
	if room := source.Room(); room < 3*len(frame) {
		t.Fatalf("room for %d bytes, less than three frames", room)
	}

	var played [][]byte
	sink.Frame = func(f []byte) { played = append(played, append([]byte(nil), f...)) }
	packet, err := source.Carry([][]byte{frame, frame, frame}, 3*h.Samples())
	if err != nil {
		t.Fatal(err)
	}
	pump(t, source, sink, []l2cap.Frame{packet})
	if len(played) != 3 || !bytes.Equal(played[0], frame) {
		t.Errorf("the sink heard %d frames", len(played))
	}

	var told time.Duration
	source.Delayed = func(e *avdtp.Endpoint) { told = e.Delay }
	report, err := sink.Report(180 * time.Millisecond)
	if err != nil || len(report) == 0 {
		t.Fatalf("the sink sent no delay report: %v", err)
	}
	for _, f := range report {
		wired, _ := l2cap.ParseFrame(f.Marshal())
		back, err := source.Receive(wired)
		if err != nil {
			t.Fatal(err)
		}
		pump(t, source, sink, back)
	}
	if told != 180*time.Millisecond || source.Endpoint().Delay != 180*time.Millisecond {
		t.Errorf("the source heard a delay of %v", told)
	}
}

func TestASpeakerThatOpensSignallingIsDiscovered(t *testing.T) {
	source := NewSource()
	speaker := l2cap.NewManager(l2cap.MTUDefault)

	ask, err := speaker.Connect(SinkPSM)
	if err != nil {
		t.Fatal(err)
	}
	queue := []l2cap.Frame{l2cap.Signal(ask)}
	var heard []avdtp.Message
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 50 {
			t.Fatal("the two ends never went quiet")
		}
		f := queue[0]
		queue = queue[1:]
		out, err := source.Receive(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range out {
			if o.CID != l2cap.CIDSignalling {
				m, err := avdtp.ParseMessage(o.Payload)
				if err != nil {
					t.Fatal(err)
				}
				heard = append(heard, m)
				continue
			}
			back, err := speaker.Handle(o)
			if err != nil {
				t.Fatal(err)
			}
			if len(back) > 0 {
				queue = append(queue, l2cap.Signal(back...))
			}
		}
	}

	if source.Stage() != Discovering {
		t.Errorf("the source is %v", source.Stage())
	}
	if len(heard) != 1 || heard[0].Signal != avdtp.SignalDiscover ||
		heard[0].Type != avdtp.Command {
		t.Errorf("the speaker heard %+v", heard)
	}
}

type refusing struct {
	*Sink
	signal byte
}

func (r refusing) Receive(f l2cap.Frame) ([]l2cap.Frame, error) {
	out, err := r.Sink.Receive(f)
	for i, o := range out {
		m, perr := avdtp.ParseMessage(o.Payload)
		if perr == nil && m.Type == avdtp.ResponseAccept && m.Signal == r.signal &&
			o.CID != l2cap.CIDSignalling {
			out[i].Payload = avdtp.Message{
				Label: m.Label, Type: avdtp.ResponseReject, Signal: m.Signal,
				Data: []byte{avdtp.ErrorNotSupported},
			}.Marshal()
		}
	}
	return out, err
}

func TestARefusalStopsTheSource(t *testing.T) {
	sink := refusing{NewSink("Speaker", l2cap.MTUDefault), avdtp.SignalSetConfig}
	source := NewSource()

	first, err := source.Begin()
	if err != nil {
		t.Fatal(err)
	}

	queue := first
	var refused error
	for len(queue) > 0 && refused == nil {
		var next []l2cap.Frame
		for _, f := range queue {
			back, err := sink.Receive(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range back {
				more, err := source.Receive(b)
				if err != nil {
					refused = err
					break
				}
				next = append(next, more...)
			}
		}
		queue = next
	}

	if refused == nil {
		t.Fatal("a refused configuration went unreported")
	}
	if source.Stage() != Configuring {
		t.Errorf("the source moved on to %v after the refusal", source.Stage())
	}
}

// The answer in parts of size bytes, the continuation the offset of the next.
type splitting struct {
	*Sink
	size  int
	list  []byte
	parts int
}

func (s *splitting) Receive(f l2cap.Frame) ([]l2cap.Frame, error) {
	ch := s.l2.Channel(f.CID)
	if ch == nil || ch.PSM != l2cap.PSMSDP {
		return s.Sink.Receive(f)
	}
	p, err := sdp.ParsePDU(f.Payload)
	if err != nil || p.ID != sdp.PDUSearchAttributeRequest {
		return s.Sink.Receive(f)
	}
	search, err := sdp.ParseSearchAttribute(p.Params)
	if err != nil {
		return nil, err
	}

	if len(search.Continuation) == 0 {
		whole, err := s.answer(p, l2cap.MTUDefault)
		if err != nil {
			return nil, err
		}
		s.list, _, err = sdp.SplitSearchAttributeResponse(whole.Params)
		if err != nil {
			return nil, err
		}
	}

	from := 0
	if len(search.Continuation) == 2 {
		from = int(binary.BigEndian.Uint16(search.Continuation))
	}
	to := min(from+s.size, len(s.list))
	params := binary.BigEndian.AppendUint16(nil, uint16(to-from))
	params = append(params, s.list[from:to]...)
	if to < len(s.list) {
		params = append(params, 2)
		params = binary.BigEndian.AppendUint16(params, uint16(to))
	} else {
		params = append(params, 0)
	}
	s.parts++

	answer := sdp.PDU{
		ID:          sdp.PDUSearchAttributeResponse,
		Transaction: p.Transaction,
		Params:      params,
	}
	return send(ch, answer.Marshal()), nil
}

func TestASpeakerThatAnswersInPartsIsFound(t *testing.T) {
	sink := &splitting{Sink: NewSink("Speaker", l2cap.MTUDefault), size: 20}
	source := NewSource()

	first, err := source.Begin()
	if err != nil {
		t.Fatal(err)
	}
	pump(t, source, sink, first)

	if sink.parts < 2 {
		t.Fatalf("the speaker answered in %d parts; the test needs more", sink.parts)
	}
	if source.Stage() != Suspended {
		t.Fatalf("the source stopped at %v", source.Stage())
	}
}
