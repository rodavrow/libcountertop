package bt

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/avdtp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avrcp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/l2cap"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/obex"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/sbc"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/sdp"
)

type Stage int

const (
	Looking Stage = iota
	Searching
	Signalling
	Discovering
	Asking
	Configuring
	Opening
	Carrying
	Starting
	Streaming
	Suspended
)

func (s Stage) String() string {
	switch s {
	case Searching:
		return "searching"
	case Signalling:
		return "signalling"
	case Discovering:
		return "discovering"
	case Asking:
		return "asking"
	case Configuring:
		return "configuring"
	case Opening:
		return "opening"
	case Carrying:
		return "carrying"
	case Starting:
		return "starting"
	case Streaming:
		return "streaming"
	case Suspended:
		return "suspended"
	}
	return "looking"
}

type Source struct {
	l2     *l2cap.Manager
	stream *avdtp.Server
	ask    avdtp.Client

	stage Stage
	psm   uint16

	finding    uint16
	signalling uint16
	transport  uint16
	remoting   uint16

	gathered    []byte
	rounds      int
	transaction uint16

	candidates []avdtp.SEP
	codec      avdtp.SBC
	config     []avdtp.Capability

	sequence  uint16
	timestamp uint32

	remote  avrcp.Target
	volume  avrcp.Remote
	level   func() int
	art     obex.Responder
	presses avrcp.Reassembler
	served  []sdp.Record

	Ready   func(*avdtp.Endpoint)
	Started func(*avdtp.Endpoint)
	Stopped func(*avdtp.Endpoint)
	Delayed func(*avdtp.Endpoint)
}

func NewSource() *Source {
	s := &Source{
		l2:     l2cap.NewManager(MTU),
		stream: avdtp.NewSourceServer(SEID),
		psm:    SinkPSM,
	}
	s.l2.Serve(SinkPSM)
	s.l2.Serve(ControlPSM)
	s.l2.Serve(l2cap.PSMSDP)
	s.l2.Serve(ArtPSM)
	s.l2.Serve(BrowsePSM)
	s.served = []sdp.Record{
		sdp.AudioSource(0x00010003, "", SinkPSM, sdp.FeatureSourcePlayer),
		sdp.CoverArt(sdp.RemoteControl(0x00010004, "", ControlPSM, BrowsePSM,
			sdp.UUIDAVRemoteControlTarget, sdp.CategoryPlayer), ArtPSM),
	}
	s.stream.Started = func(e *avdtp.Endpoint) {
		s.stage = Streaming
		if s.Started != nil {
			s.Started(e)
		}
	}
	s.stream.Delayed = func(e *avdtp.Endpoint) {
		if s.Delayed != nil {
			s.Delayed(e)
		}
	}
	s.stream.Stopped = func(e *avdtp.Endpoint) {
		if s.Stopped != nil {
			s.Stopped(e)
		}
	}
	return s
}

func (s *Source) Stage() Stage { return s.stage }

func (s *Source) Endpoint() *avdtp.Endpoint { return s.stream.Endpoint(SEID) }

func (s *Source) Codec() avdtp.SBC { return s.codec }

func (s *Source) Streaming() bool { return s.Endpoint().State == avdtp.Streaming }

func (s *Source) Sending() bool { return s.stage == Streaming && s.Streaming() }

func (s *Source) Suspend() ([]l2cap.Frame, error) {
	if !s.Sending() {
		return nil, nil
	}
	s.stage = Suspended
	return s.command(s.ask.Ask(avdtp.SignalSuspend, avdtp.AddressTo(s.Endpoint().Remote)))
}

func (s *Source) Resume() ([]l2cap.Frame, error) {
	if s.stage != Suspended {
		return nil, nil
	}
	switch s.Endpoint().State {
	case avdtp.Streaming:
		s.stage = Streaming
		return nil, nil
	case avdtp.Opened:
		s.stage = Starting
		return s.command(s.ask.Ask(avdtp.SignalStart, avdtp.AddressTo(s.Endpoint().Remote)))
	}
	return nil, nil
}

func (s *Source) Unsent() {
	if s.stage == Starting {
		s.stage = Suspended
	}
}

const mediaHeader = 13

const MostFrames = 15

func (s *Source) Room() int {
	ch := s.l2.Channel(s.transport)
	if ch == nil || ch.State != l2cap.Open {
		return 0
	}
	mtu := int(ch.MTU)
	if mtu <= 0 {
		mtu = l2cap.MTUDefault
	}
	return mtu - mediaHeader
}

func (s *Source) Carry(frames [][]byte, samples int) (l2cap.Frame, error) {
	ch := s.l2.Channel(s.transport)
	if ch == nil || ch.State != l2cap.Open {
		return l2cap.Frame{}, fmt.Errorf("bt: the media channel is not open")
	}
	if len(frames) == 0 || len(frames) > MostFrames {
		return l2cap.Frame{}, fmt.Errorf("bt: %d frames in one packet", len(frames))
	}

	m := avdtp.Media{
		Sequence:  s.sequence,
		Timestamp: s.timestamp,
		SSRC:      1,
		Count:     len(frames),
		Payload:   bytes.Join(frames, nil),
	}
	s.sequence++
	s.timestamp += uint32(samples)
	return l2cap.Frame{CID: ch.Remote, Payload: m.Marshal()}, nil
}

func Header(c avdtp.SBC) (sbc.Header, error) {
	rate, ok := c.Rate()
	if !ok || !c.Chosen() {
		return sbc.Header{}, fmt.Errorf("bt: %+v is not one configuration", c)
	}
	h := sbc.Header{Rate: rate, Subbands: 8, Bitpool: int(c.MaxBitpool)}
	switch c.Channels {
	case avdtp.ChannelMono:
		h.Mode = sbc.Mono
	case avdtp.ChannelDualChannel:
		h.Mode = sbc.DualChannel
	case avdtp.ChannelStereo:
		h.Mode = sbc.Stereo
	default:
		h.Mode = sbc.JointStereo
	}
	switch c.Blocks {
	case avdtp.Block4:
		h.Blocks = 4
	case avdtp.Block8:
		h.Blocks = 8
	case avdtp.Block12:
		h.Blocks = 12
	default:
		h.Blocks = 16
	}
	if c.Subbands == avdtp.Subbands4 {
		h.Subbands = 4
	}
	h.Allocation = sbc.Loudness
	if c.Allocation == avdtp.AllocationSNR {
		h.Allocation = sbc.SNR
	}
	return h, nil
}

func (s *Source) Begin() ([]l2cap.Frame, error) {
	c, err := s.open(l2cap.PSMSDP, &s.finding)
	if err != nil {
		return nil, err
	}
	s.stage = Looking
	return []l2cap.Frame{l2cap.Signal(c)}, nil
}

func (s *Source) open(psm uint16, at *uint16) (l2cap.Command, error) {
	c, err := s.l2.Connect(psm)
	if err != nil {
		return l2cap.Command{}, err
	}
	req, err := l2cap.ParseConnect(c)
	if err != nil {
		return l2cap.Command{}, err
	}
	*at = req.SourceCID
	return c, nil
}

func (s *Source) opened(cid uint16) bool {
	ch := s.l2.Channel(cid)
	return ch != nil && ch.State == l2cap.Open
}

func (s *Source) Receive(f l2cap.Frame) ([]l2cap.Frame, error) {
	if f.CID == l2cap.CIDSignalling {
		commands, err := s.l2.Handle(f)
		var out []l2cap.Frame
		if len(commands) > 0 {
			out = append(out, l2cap.Signal(commands...))
		}
		var refused l2cap.Refused
		if errors.As(err, &refused) && refused.PSM == ControlPSM {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		s.adopt()
		more, err := s.advance()
		out = append(out, more...)
		return append(out, s.startVolume()...), err
	}

	ch := s.l2.Channel(f.CID)
	if ch == nil {
		return nil, fmt.Errorf("bt: data on channel %#x, which is not open", f.CID)
	}
	if ch.PSM == ControlPSM {
		return s.controlled(ch, f.Payload)
	}
	if ch.PSM == BrowsePSM {
		m, err := avrcp.ParseTransport(f.Payload)
		if err != nil {
			return nil, err
		}
		mtu := int(ch.MTU)
		if mtu <= 0 {
			mtu = l2cap.MTUDefault
		}
		var out []l2cap.Frame
		for _, a := range s.remote.Browse(m, mtu) {
			out = append(out, l2cap.Frame{CID: ch.Remote, Payload: a.Marshal()})
		}
		return out, nil
	}
	if ch.PSM == ArtPSM {
		mtu := int(ch.MTU)
		if mtu <= 0 {
			mtu = l2cap.MTUDefault
		}
		if answer := s.art.Answer(f.Payload, mtu); answer != nil {
			return []l2cap.Frame{{CID: ch.Remote, Payload: answer}}, nil
		}
		return nil, nil
	}
	if ch.PSM == l2cap.PSMSDP && !ch.Ours {
		return s.described(ch, f.Payload)
	}

	switch f.CID {
	case s.finding:
		return s.searched(f.Payload)
	case s.signalling:
		return s.signal(ch, f.Payload)
	case s.transport:
		return nil, nil
	}
	return nil, fmt.Errorf("bt: channel %#x carries nothing this understands", f.CID)
}

func (s *Source) Pressed(f func(op byte)) { s.remote.Pressed = f }

func (s *Source) Volume(level func() int, heard func(percent int)) {
	s.level, s.volume.Heard = level, heard
}

func (s *Source) Absolute() bool { return s.volume.Absolute() }

func (s *Source) Images(f func(handle string) (image []byte, known bool)) { s.art.Image = f }

func (s *Source) ImagesReady() []l2cap.Frame {
	answer := s.art.Ready()
	if answer == nil {
		return nil
	}
	for _, ch := range s.l2.Open() {
		if ch.PSM == ArtPSM {
			return []l2cap.Frame{{CID: ch.Remote, Payload: answer}}
		}
	}
	return nil
}

func (s *Source) currentLevel() int {
	if s.level == nil {
		return 100
	}
	return s.level()
}

func (s *Source) SetVolume(percent int) []l2cap.Frame {
	return s.remoteControl(s.volume.Set(percent))
}

func (s *Source) startVolume() []l2cap.Frame {
	for _, ch := range s.l2.Open() {
		if ch.PSM == ControlPSM {
			return s.remoteControl(s.volume.Start())
		}
	}
	return nil
}

func (s *Source) remoteControl(messages []avrcp.Transport) []l2cap.Frame {
	if len(messages) == 0 {
		return nil
	}
	for _, ch := range s.l2.Open() {
		if ch.PSM != ControlPSM {
			continue
		}
		var out []l2cap.Frame
		for _, m := range messages {
			out = append(out, send(ch, m.Marshal())...)
		}
		return out
	}
	return nil
}

func (s *Source) described(ch *l2cap.Channel, payload []byte) ([]l2cap.Frame, error) {
	p, err := sdp.ParsePDU(payload)
	if err != nil {
		return nil, err
	}
	mtu := int(ch.MTU)
	if mtu <= 0 {
		mtu = l2cap.MTUDefault
	}
	answer, err := answerSDP(s.served, p, mtu)
	if err != nil {
		return nil, err
	}
	return send(ch, answer.Marshal()), nil
}

func (s *Source) Playing(f func() (avrcp.Track, avrcp.Progress)) {
	s.remote.Playing = func() (avrcp.Track, avrcp.Progress) {
		track, progress := f()
		return s.covered(track), progress
	}
}

func (s *Source) covered(t avrcp.Track) avrcp.Track {
	if !s.art.Open() {
		t.Art = ""
	}
	return t
}

func (s *Source) PositionDue() time.Time { return s.remote.PositionDue() }

func (s *Source) Listing(list func() []avrcp.Track, pick func(i int)) {
	s.remote.Listing = func() []avrcp.Track {
		out := slices.Clone(list())
		for i := range out {
			out[i] = s.covered(out[i])
		}
		return out
	}
	s.remote.Pick = pick
}

func (s *Source) Told(track avrcp.Track, progress avrcp.Progress) []l2cap.Frame {
	return s.remoteControl(s.remote.Changed(s.covered(track), progress))
}

func (s *Source) controlled(ch *l2cap.Channel, payload []byte) ([]l2cap.Frame, error) {
	whole, err := s.presses.Push(payload)
	if err != nil || whole == nil {
		return nil, err
	}
	m, err := avrcp.ParseTransport(whole)
	if err != nil {
		return nil, err
	}
	var answers []avrcp.Transport
	if m.Type == avrcp.MessageResponse {
		answers = s.volume.Receive(m, s.currentLevel)
	} else if answers, err = s.remote.Answer(m); err != nil {
		return nil, err
	}
	var out []l2cap.Frame
	for _, a := range answers {
		out = append(out, send(ch, a.Marshal())...)
	}
	return out, nil
}

func (s *Source) adopt() {
	for _, c := range s.l2.Open() {
		if c.Ours || c.PSM != s.psm || c.Local == s.signalling || c.Local == s.transport {
			continue
		}
		switch state := s.Endpoint().State; {
		case s.signalling == 0:
			s.signalling = c.Local
			if s.stage < Signalling {
				s.stage = Signalling
			}
		case s.transport == 0 && (state == avdtp.Opened || state == avdtp.Streaming):
			s.transport = c.Local
		}
	}
}

func (s *Source) advance() ([]l2cap.Frame, error) {
	switch {
	case s.stage == Looking && s.opened(s.finding):
		s.stage = Searching
		s.gathered, s.rounds = nil, 0
		return s.search(nil)

	case s.stage == Signalling && s.opened(s.signalling):
		s.stage = Discovering
		return s.command(s.ask.Ask(avdtp.SignalDiscover))

	case s.stage == Carrying && s.opened(s.transport):
		s.stage = Suspended
		if s.Ready != nil {
			s.Ready(s.Endpoint())
		}
		if s.remoting != 0 {
			return nil, nil
		}
		c, err := s.open(ControlPSM, &s.remoting)
		if err != nil {
			return nil, err
		}
		return []l2cap.Frame{l2cap.Signal(c)}, nil
	}
	return nil, nil
}

// Each part is at most MaxBytes.
const searchParts = 32

func (s *Source) search(continuation []byte) ([]l2cap.Frame, error) {
	search := sdp.Search{
		Pattern:      []uint32{sdp.UUIDAudioSink},
		MaxBytes:     0x0400,
		Attributes:   []sdp.AttrRange{{First: 0x0000, Last: 0xffff}},
		Continuation: continuation,
	}
	s.transaction++
	p, err := search.Request(s.transaction)
	if err != nil {
		return nil, err
	}
	return send(s.l2.Channel(s.finding), p.Marshal()), nil
}

func (s *Source) searched(payload []byte) ([]l2cap.Frame, error) {
	if s.stage != Searching {
		return nil, nil
	}
	p, err := sdp.ParsePDU(payload)
	if err != nil {
		return nil, err
	}
	if p.ID != sdp.PDUSearchAttributeResponse {
		return nil, fmt.Errorf("sdp: the far end refused a search: % x", p.Params)
	}
	part, more, err := sdp.SplitSearchAttributeResponse(p.Params)
	if err != nil {
		return nil, err
	}
	s.gathered = append(s.gathered, part...)

	// A speaker with a small SDP buffer sends its answer in parts.
	if len(more) > 0 {
		s.rounds++
		if s.rounds > searchParts {
			return nil, fmt.Errorf("sdp: the far end's answer never ended")
		}
		return s.search(more)
	}

	var records []sdp.Record
	if len(s.gathered) > 0 {
		records, err = sdp.ParseRecords(s.gathered)
		if err != nil {
			return nil, err
		}
	}
	s.gathered = nil

	var sink sdp.Record
	for _, r := range records {
		if slices.Contains(sdp.Classes(r), sdp.UUIDAudioSink) {
			sink = r
			break
		}
	}
	if sink == nil {
		return nil, fmt.Errorf("bt: the far end has no audio sink")
	}
	if protocols, ok := sink.Attribute(sdp.AttrProtocols); ok {
		if psm, ok := sdp.PSM(protocols); ok {
			s.psm = psm
		}
	}

	c, err := s.open(s.psm, &s.signalling)
	if err != nil {
		return nil, err
	}
	s.stage = Signalling
	return []l2cap.Frame{l2cap.Signal(c)}, nil
}

func (s *Source) command(m avdtp.Message) ([]l2cap.Frame, error) {
	ch := s.l2.Channel(s.signalling)
	if ch == nil || ch.State != l2cap.Open {
		return nil, fmt.Errorf("bt: the stream signalling channel is not open")
	}
	return send(ch, m.Marshal()), nil
}

func (s *Source) signal(ch *l2cap.Channel, payload []byte) ([]l2cap.Frame, error) {
	m, err := avdtp.ParseMessage(payload)
	if err != nil {
		return nil, err
	}

	if m.Type == avdtp.Command {
		answer := s.stream.Handle(m)
		if answer.Signal == 0 {
			return nil, nil
		}
		return send(ch, answer.Marshal()), nil
	}

	if !s.ask.Answers(m) {
		return nil, nil
	}
	if m.Type != avdtp.ResponseAccept {
		if m.Signal == avdtp.SignalSuspend {
			s.stage = Streaming
		}
		return nil, fmt.Errorf(
			"avdtp: signal %#02x refused while %v: % x",
			m.Signal,
			s.stage,
			m.Data,
		)
	}

	switch m.Signal {
	case avdtp.SignalDiscover:
		seps, err := avdtp.ParseSEPs(m.Data)
		if err != nil {
			return nil, err
		}
		for _, sep := range seps {
			if sep.TSEP == avdtp.Sink && sep.Media == avdtp.MediaAudio && !sep.InUse {
				s.candidates = append(s.candidates, sep)
			}
		}
		return s.next()

	case avdtp.SignalGetCapabilities:
		return s.capable(m.Data)

	case avdtp.SignalSetConfig:
		e := s.Endpoint()
		e.State = avdtp.Configured
		e.Config = s.config
		s.stage = Opening
		return s.command(s.ask.Ask(avdtp.SignalOpen, avdtp.AddressTo(e.Remote)))

	case avdtp.SignalOpen:
		s.Endpoint().State = avdtp.Opened
		c, err := s.open(s.psm, &s.transport)
		if err != nil {
			return nil, err
		}
		s.stage = Carrying
		return []l2cap.Frame{l2cap.Signal(c)}, nil

	case avdtp.SignalStart:
		e := s.Endpoint()
		e.State = avdtp.Streaming
		s.stage = Streaming
		if s.Started != nil {
			s.Started(e)
		}

	case avdtp.SignalSuspend:
		s.Endpoint().State = avdtp.Opened
	}
	return nil, nil
}

func (s *Source) next() ([]l2cap.Frame, error) {
	if len(s.candidates) == 0 {
		return nil, fmt.Errorf("bt: the far end has no free audio sink that takes sbc")
	}
	s.stage = Asking
	return s.command(s.ask.Ask(avdtp.SignalGetCapabilities, avdtp.AddressTo(s.candidates[0].SEID)))
}

func (s *Source) capable(data []byte) ([]l2cap.Frame, error) {
	sep := s.candidates[0]
	s.candidates = s.candidates[1:]

	caps, err := avdtp.ParseCapabilities(data)
	if err != nil {
		return nil, err
	}
	codec, ok := avdtp.Find(caps, avdtp.CatMediaCodec)
	if !ok {
		return s.next()
	}
	theirs, err := avdtp.ParseSBC(codec)
	if err != nil {
		return s.next()
	}
	chosen, err := avdtp.Choose(theirs, avdtp.SourceSBC())
	if err != nil {
		return nil, err
	}

	_, delays := avdtp.Find(caps, avdtp.CatDelayReporting)
	asked := avdtp.Configure(sep.SEID, SEID, chosen, delays)
	if s.config, err = avdtp.ParseCapabilities(asked[2:]); err != nil {
		return nil, err
	}

	s.codec = chosen
	s.Endpoint().Remote = sep.SEID
	s.stage = Configuring
	return s.command(s.ask.Ask(avdtp.SignalSetConfig, asked...))
}

func (s *Source) Forget() {
	s.l2.Forget()
	s.stream.Forget()
	s.stage = Looking
	s.finding, s.signalling, s.transport, s.remoting = 0, 0, 0, 0
	s.gathered, s.rounds, s.transaction = nil, 0, 0
	s.candidates = nil
	s.codec, s.config = avdtp.SBC{}, nil
	s.sequence, s.timestamp = 0, 0
	s.presses = avrcp.Reassembler{}
	s.volume.Reset()
	s.art.Reset()
}
