package a2dp

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/mix"
	"github.com/ygelfand/libcountertop/pkg/audio/volume"

	bt "github.com/ygelfand/libcountertop/pkg/bluetooth"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avdtp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/avrcp"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/l2cap"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
	"github.com/ygelfand/libcountertop/pkg/bluetooth/sbc"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const sharedBitpool = 35

type output struct {
	links   *connections
	address pair.Addr
	handle  uint16
	name    string
	source  *bt.Source

	sum     []int32
	idle    bool
	encoder *sbc.Encoder
	most    int
	least   int
	pcm     []int16
	frames  [][]byte
	dropped int

	backlog       float64
	packetBytes   int
	packetSamples int
}

const backlogSmoothing = 0.05

func (o *output) begin(c *connections) {
	send := c.send
	o.source = bt.NewSource()
	ready := func(e *avdtp.Endpoint, what string) {
		codec, _ := e.Codec()
		h, err := bt.Header(codec)
		if err == nil {
			o.encoder, err = sbc.NewEncoder(h)
		}
		if err != nil {
			slog.Warn("bluetooth out", "address", o.address, "err", err)
			return
		}
		o.most, o.least = int(codec.MaxBitpool), max(int(codec.MinBitpool), 2)
		o.pcm, o.frames = o.pcm[:0], nil
		slog.Info("bluetooth out "+what, "address", o.address, "name", o.name,
			"rate", h.Rate, "mode", h.Mode, "bitpool", h.Bitpool, "room", o.source.Room())
		c.changed()
	}
	o.source.Pressed(func(op byte) { o.pressed(c.host.options.Player, op) })
	o.source.Playing(func() (avrcp.Track, avrcp.Progress) {
		return c.host.described(c.host.options.Player.Now())
	})
	o.source.Images(c.host.artwork.image)
	o.source.Listing(func() []avrcp.Track {
		return c.host.queueTracks(c.host.options.Player.Now())
	}, func(i int) {
		queue := c.host.options.Player.Now().Queue
		if i < len(queue) && queue[i].Play != nil {
			slog.Info("bluetooth out picked", "address", o.address, "name", o.name,
				"title", queue[i].Title)
			queue[i].Play()
		}
	})
	o.source.Volume(c.host.options.Volume.Level, func(percent int) {
		slog.Info("bluetooth out volume", "address", o.address, "name", o.name, "level", percent)
		c.heard.Store(int32(percent) + 1)
		c.poke()
	})
	o.source.Ready = func(e *avdtp.Endpoint) { ready(e, "ready") }
	o.source.Started = func(e *avdtp.Endpoint) { ready(e, "streaming") }
	o.source.Stopped = func(*avdtp.Endpoint) {
		o.encoder = nil
		slog.Info("bluetooth out suspended", "address", o.address, "name", o.name)
		c.changed()
	}
	o.source.Delayed = func(e *avdtp.Endpoint) {
		slog.Info("bluetooth out delay", "address", o.address, "name", o.name, "delay", e.Delay)
		c.changed()
	}

	frames, err := o.source.Begin()
	if err != nil {
		slog.Warn("bluetooth out", "address", o.address, "err", err)
		return
	}
	slog.Info("bluetooth out", "address", o.address, "stage", o.source.Stage())
	for _, f := range frames {
		if err := send(o.handle, f.Marshal()); err != nil {
			slog.Warn("bluetooth out", "address", o.address, "err", err)
		}
	}
}

func (s *Sink) queueTracks(now nowplaying.Now) []avrcp.Track {
	_, queued := s.covers(now)
	out := make([]avrcp.Track, len(now.Queue))
	for i, tr := range now.Queue {
		out[i] = avrcp.Track{Title: tr.Title, Artist: tr.Artist, Duration: tr.Length,
			Art: queued[i]}
	}
	return out
}

func (s *Sink) covers(now nowplaying.Now) (playing string, queued []string) {
	shown := map[uint64]bool{now.ArtID: true}
	playing = s.artwork.of(now.ArtID, now.Art)
	queued = make([]string, len(now.Queue))
	for i, tr := range now.Queue {
		shown[tr.ArtID] = true
		queued[i] = s.artwork.of(tr.ArtID, tr.Art)
	}
	s.artwork.keep(shown)
	return playing, queued
}

func (s *Sink) described(now nowplaying.Now) (avrcp.Track, avrcp.Progress) {
	progress := avrcp.Progress{
		Length:   now.Length,
		Position: now.Elapsed,
		Status:   avrcp.StatusStopped,
	}
	switch {
	case now.Paused:
		progress.Status = avrcp.StatusPaused
	case now.Playing:
		progress.Status = avrcp.StatusPlaying
	default:
		return avrcp.Track{}, progress
	}
	playing, _ := s.covers(now)
	return avrcp.Track{
			Title:    now.Title,
			Artist:   now.Artist,
			Album:    now.Album,
			Duration: now.Length,
			Art:      playing,
		},
		progress
}

func (s *Sink) Shown(now nowplaying.Now) {
	if links := s.connections(); links != nil {
		links.shown.Store(&now)
		links.poke()
	}
}

func (c *connections) tell() {
	now := c.shown.Swap(nil)
	if now == nil {
		return
	}
	track, progress := c.host.described(*now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.send == nil {
		return
	}
	for _, o := range c.outputs {
		if o.source != nil {
			o.signal(o.source.Told(track, progress), nil, c.send)
		}
	}
}

func (o *output) pressed(p Player, op byte) {
	slog.Info("bluetooth out button", "address", o.address, "name", o.name,
		"button", avrcp.ButtonName(op))
	switch op {
	case avrcp.OpPlay:
		p.Unpause()
	case avrcp.OpPause:
		p.Pause()
	case avrcp.OpStop:
		p.Stop()
	case avrcp.OpNext:
		p.Next()
	case avrcp.OpPrevious:
		p.Previous()
	}
}

func (o *output) receive(pdu []byte) ([][]byte, error) {
	if o.source == nil {
		return nil, nil
	}
	f, err := l2cap.ParseFrame(pdu)
	if err != nil {
		return nil, err
	}

	was := o.source.Stage()
	out, err := o.source.Receive(f)
	if now := o.source.Stage(); now != was {
		slog.Info("bluetooth out", "address", o.address, "stage", now)
	}
	if err != nil {
		slog.Warn("bluetooth out", "address", o.address, "stage", o.source.Stage(), "err", err)
	}

	replies := make([][]byte, 0, len(out))
	for _, r := range out {
		replies = append(replies, r.Marshal())
	}
	return replies, err
}

func (o *output) stage() string {
	if o.source == nil {
		return "pairing"
	}
	return o.source.Stage().String()
}

func (o *output) ready() bool { return o.source != nil && o.encoder != nil }

func (o *output) playing() bool { return o.ready() && o.source.Sending() }

func (o *output) signal(frames []l2cap.Frame, err error, send func(uint16, []byte) error) bool {
	if err != nil {
		slog.Warn("bluetooth out", "address", o.address, "stage", o.source.Stage(), "err", err)
	}
	sent := true
	for _, f := range frames {
		if err := send(o.handle, f.Marshal()); err != nil {
			slog.Warn("bluetooth out", "address", o.address, "err", err)
			sent = false
		}
	}
	return sent
}

func trimGain(db int) float64 { return math.Pow(10, float64(db)/20) }

func (o *output) reported() time.Duration {
	if o.source == nil {
		return 0
	}
	return o.source.Endpoint().Delay
}

func (o *output) delay() time.Duration {
	d := o.reported()
	if o.links != nil {
		d += o.links.host.offset(o.address.String())
	}
	if o.encoder != nil {
		d += time.Duration(o.backlog * float64(time.Second) / float64(o.encoder.Header.Rate))
	}
	return max(d, 0)
}

func (o *output) measure(held func(uint16) (int, int)) {
	if o.encoder == nil {
		return
	}
	h := o.encoder.Header
	frames := len(o.pcm)/h.Channels() + len(o.frames)*h.Samples()
	if held != nil && o.packetBytes > 0 {
		if n, size := held(o.handle); n > 0 && size > 0 {
			frames += n * o.packetSamples / ((o.packetBytes + size - 1) / size)
		}
	}
	o.backlog += (float64(frames) - o.backlog) * backlogSmoothing
}

func (o *output) Render(parts []mix.Part, out []int16) {
	o.idle = len(parts) == 0 && !o.links.host.options.Engine.Active()
	host := o.links.host
	gain := float32(trimGain(host.trim(o.address.String())))
	absolute := o.source.Absolute()
	media := volume.Gain(host.options.Volume.Level())
	if cap(o.sum) < len(out) {
		o.sum = make([]int32, len(out))
	}
	sum := o.sum[:len(out)]
	clear(sum)
	mediaOnly := host.MediaOnly()
	for _, p := range parts {
		if mediaOnly && p.Stream != schema.StreamMedia {
			continue
		}
		level := p.Level
		switch {
		case !absolute || level == 0:
		case p.Stream == schema.StreamMedia:
			level = 1
		case media > 0:
			level /= media
		}
		if level *= gain; level != 0 {
			for i, v := range p.Samples {
				sum[i] += int32(float32(v) * level)
			}
		}
	}
	for i, v := range sum {
		out[i] = mix.Clamp(v)
	}
}

func (o *output) InRoom() bool { return o.links.host.inRoom(o.address.String()) }

func (o *output) Carries(s schema.Stream) bool {
	return s == schema.StreamMedia || !o.links.host.MediaOnly()
}

func (o *output) Write(_ context.Context, out []int16) error {
	c := o.links
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.send == nil || !o.ready() {
		return nil
	}
	switch {
	case o.source.Stage() == bt.Suspended && !o.idle:
		frames, err := o.source.Resume()
		if len(frames) > 0 {
			slog.Info("bluetooth out resuming", "address", o.address, "name", o.name)
		}
		if !o.signal(frames, err, c.send) {
			o.source.Unsent()
		}
		if !o.source.Sending() {
			return nil
		}
	case !o.source.Sending():
		return nil
	case o.idle:
		slog.Info("bluetooth out suspending", "address", o.address, "name", o.name)
		o.pcm, o.frames = o.pcm[:0], nil
		frames, err := o.source.Suspend()
		o.signal(frames, err, c.send)
		c.changed()
		return nil
	}
	playing := 0
	for _, other := range c.outputs {
		if other.playing() {
			playing++
		}
	}
	bitpool := math.MaxInt
	if playing > 1 {
		bitpool = sharedBitpool
	}
	if radio := c.host.options.Radio; radio != nil {
		if r := radio(); r != nil {
			o.measure(r.Held)
		}
	}
	o.play(out, c.send, bitpool)
	return nil
}

func (o *output) Delay() time.Duration {
	o.links.mu.Lock()
	defer o.links.mu.Unlock()
	return o.delay()
}

func (o *output) play(samples []int16, send func(uint16, []byte) error, bitpool int) {
	o.encoder.Header.Bitpool = min(max(bitpool, o.least), o.most)
	h := o.encoder.Header
	step := h.Samples() * h.Channels()

	o.pcm = append(o.pcm, samples...)
	at := 0
	for ; at+step <= len(o.pcm); at += step {
		f, err := o.encoder.Encode(o.pcm[at : at+step])
		if err != nil {
			slog.Warn("bluetooth out encoding", "address", o.address, "err", err)
			o.pcm = o.pcm[:0]
			return
		}
		o.frames = append(o.frames, f)
	}
	o.pcm = o.pcm[:copy(o.pcm, o.pcm[at:])]

	per := min(o.source.Room()/h.Length(), bt.MostFrames)
	if per <= 0 {
		o.frames = nil
		return
	}
	for len(o.frames) >= per {
		packet, err := o.source.Carry(o.frames[:per], per*h.Samples())
		o.frames = o.frames[per:]
		if err == nil {
			pdu := packet.Marshal()
			o.packetBytes, o.packetSamples = len(pdu), per*h.Samples()
			err = send(o.handle, pdu)
		}
		if err != nil {
			if o.dropped++; o.dropped%100 == 1 {
				slog.Warn("bluetooth out dropped", "address", o.address, "times", o.dropped,
					"err", err)
			}
		}
	}
	if len(o.frames) == 0 {
		o.frames = nil
	}
}

func (c *connections) pairs() *pair.Manager {
	c.host.mu.Lock()
	defer c.host.mu.Unlock()
	return c.host.pairs
}

func (c *connections) speaking(a pair.Addr) bool {
	if pairs := c.pairs(); pairs != nil {
		if p := pairs.Peer(a); p != nil && p.Ours {
			return true
		}
	}
	return c.host.remembers(a.String())
}

func (c *connections) linked(handle uint16) {
	o := c.outputs[handle]
	if o == nil || o.source != nil || c.send == nil {
		return
	}
	p := c.pairs().Connected(handle)
	if p == nil || p.Ours && !p.Encrypted {
		return
	}
	o.begin(c)
}

func (c *connections) changed() {
	engine := c.host.options.Engine
	for _, o := range c.outputs {
		if o.ready() {
			engine.Add(o)
		} else {
			engine.Remove(o)
		}
	}
	c.host.notify()
}
