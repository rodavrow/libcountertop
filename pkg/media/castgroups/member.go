package castgroups

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/pion/opus"

	"github.com/ygelfand/libcountertop/pkg/audio/background"
	"github.com/ygelfand/libcountertop/pkg/audio/timed"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	dialWait   = 5 * time.Second
	syncEvery  = 200 * time.Millisecond
	retryAfter = 2 * time.Second
	opusMost   = 5760
)

type Identity struct {
	Name         string
	UDN          string
	CloudID      string
	Capabilities int32
	Volume       float32
	Muted        bool
}

type Arbitration interface {
	Took(background.Producer)
	Gave(background.Producer)
}

type Config struct {
	Identity    func() Identity
	Certificate func(context.Context) (tls.Certificate, error)
	Output      *timed.Output
	Arbitration Arbitration
	Media       Media
	Volume      func(level float32, muted bool)
}

type Member struct {
	group string
	name  string
	cfg   Config
	epoch time.Time
	zone  *mdnswatch.Watcher

	sending sync.Mutex
	conn    io.Writer

	mu       sync.Mutex
	shown    showing
	requests int64
	gain     float32
	told     *Volume
	leader   netip.Addr
	clock    *Sync
	timeline timed.Clock
	keys     Keys
	decoder  *opus.Decoder
	pcm      []int16
	playing  bool
}

func NewMember(group string, epoch time.Time, cfg Config) *Member {
	return &Member{
		group: group,
		cfg:   cfg,
		epoch: epoch,
		gain:  1,
		pcm:   make([]int16, opusMost*timed.Channels),
	}
}

func (m *Member) Run(ctx context.Context) {
	for ctx.Err() == nil {
		at, err := findLeader(ctx, m.zone, m.group, m.cfg.Identity().UDN)
		if err == nil {
			slog.Info("cast group following", "group", m.group, "leader", at)
			err = m.follow(ctx, at)
		}
		if ctx.Err() != nil {
			return
		}
		slog.Warn("cast group not followed", "group", m.group, "err", err)
		select {
		case <-ctx.Done():
		case <-time.After(retryAfter):
		}
	}
}

func (m *Member) isPlaying() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.playing
}

func (m *Member) Leader() (netip.Addr, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.leader, m.leader.IsValid()
}

func (m *Member) follow(ctx context.Context, at netip.AddrPort) error {
	cert, err := m.cfg.Certificate(ctx)
	if err != nil {
		return err
	}
	d := net.Dialer{Timeout: dialWait}
	raw, err := d.DialContext(ctx, "tcp", at.String())
	if err != nil {
		return err
	}
	conn := tls.Client(raw, &tls.Config{
		InsecureSkipVerify: true,
		MaxVersion:         tls.VersionTLS12,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &cert, nil
		},
	})
	defer conn.Close()
	hctx, cancel := context.WithTimeout(ctx, dialWait*3)
	err = conn.HandshakeContext(hctx)
	cancel()
	if err != nil {
		return fmt.Errorf("castgroups: handshake with %s: %w", at, err)
	}

	id := m.cfg.Identity()
	hello := Hello{
		Group:        m.group,
		AudioPort:    AudioPort,
		Name:         id.Name,
		UDN:          id.UDN,
		Volume:       id.Volume,
		Muted:        id.Muted,
		Capabilities: id.Capabilities,
		CloudID:      id.CloudID,
		TimeSyncPort: cast.ZonePort,
	}
	join := Connect{Group: m.group, LeaderTimeSync: true}
	if err := WriteFrame(conn, join.Marshal()); err != nil {
		return err
	}
	if err := WriteFrame(conn, hello.Marshal()); err != nil {
		return err
	}
	m.mu.Lock()
	m.told = nil
	m.mu.Unlock()
	m.sending.Lock()
	m.conn = conn
	m.sending.Unlock()
	defer func() {
		m.sending.Lock()
		m.conn = nil
		m.sending.Unlock()
	}()

	clock := NewSync(time.Now())
	m.mu.Lock()
	m.leader, m.clock = at.Addr(), clock
	m.mu.Unlock()
	defer m.left()

	sctx, stop := context.WithCancel(ctx)
	defer stop()
	l := &link{ctx: sctx, at: at, clock: clock}
	defer l.idle()
	safe.Go("cast group close", func() {
		<-sctx.Done()
		_ = conn.Close()
	})

	for {
		body, err := ReadFrame(conn)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("castgroups: leader %s: %w", at, err)
		}
		slog.Debug("cast group message", "group", m.group, "hex", hex.EncodeToString(body))
		c, err := ParseControl(body)
		if err != nil {
			slog.Warn("cast group message unreadable", "group", m.group, "err", err)
			continue
		}
		m.handle(c, l)
	}
}

func (m *Member) handle(c Control, l *link) {
	if c.Connect != nil {
		slog.Info("cast group leader answered", "group", m.group,
			"leader time sync", c.Connect.LeaderTimeSync)
	}
	if c.Start != nil {
		l.syncing()
		m.started(*c.Start, l.clock)
	}
	if c.Pause != nil || c.Stop != nil {
		slog.Info("cast group paused", "group", m.group, "stop", c.Stop != nil)
		l.idle()
		if c.Stop != nil {
			m.cfg.Output.Flush()
		} else {
			m.cfg.Output.Freeze()
		}
		m.mu.Lock()
		m.shown.state = "PAUSED"
		m.mu.Unlock()
		m.changed()
	}
	if c.Unlaunch != nil {
		slog.Info("cast group unlaunched", "group", m.group, "reason", c.Unlaunch.Reason)
		l.idle()
		m.cfg.Output.Flush()
		m.ended()
	}
	if c.Resume != nil {
		slog.Info(
			"cast group resumed",
			"group",
			m.group,
			"paused",
			c.Resume.Paused,
			"first",
			c.Resume.First,
		)
		l.syncing()
		m.cfg.Output.Thaw(c.Resume.Paused)
		m.sound()
	}
	if c.Volume != nil {
		slog.Debug("cast group volume", "group", m.group,
			"level", c.Volume.Level, "muted", c.Volume.Muted)
		told := *c.Volume
		m.mu.Lock()
		m.told = &told
		m.mu.Unlock()
		if m.cfg.Volume != nil {
			m.cfg.Volume(min(max(c.Volume.Level, 0), 1), c.Volume.Muted)
		}
	}
	if c.Muted != nil {
		slog.Debug("cast group muted", "group", m.group, "muted", *c.Muted)
	}
	for _, j := range c.Media {
		slog.Debug("cast group media", "group", m.group, "json", j)
		m.heard(j)
	}
	for _, n := range c.Namespace {
		slog.Debug(
			"cast group namespace",
			"group",
			m.group,
			"namespace",
			n.Namespace,
			"json",
			n.JSON,
		)
	}
	if c.StreamVolume != nil {
		slog.Debug("cast group stream volume", "group", m.group, "level", *c.StreamVolume)
		m.mu.Lock()
		m.gain = *c.StreamVolume
		m.mu.Unlock()
	}
}

func (m *Member) started(s Start, clock *Sync) {
	if err := m.keys.Start(s); err != nil {
		slog.Warn("cast group stream refused", "group", m.group, "stream", s.Stream, "err", err)
		return
	}
	dec, err := opus.NewDecoderWithOutput(timed.Rate, timed.Channels)
	if err != nil {
		slog.Warn("cast group decoder", "err", err)
		return
	}
	var timeline timed.Clock = syncClock{clock}
	if s.Origin != 0 {
		timeline = streamClock{m.epoch.Add(s.Origin)}
	}
	m.mu.Lock()
	m.decoder = &dec
	m.timeline = timeline
	if s.Volume > 0 {
		m.gain = s.Volume
	}
	was := m.playing
	m.playing = true
	m.mu.Unlock()

	m.cfg.Output.Flush()
	m.cfg.Output.Use(timeline)
	if !was {
		m.open()
	}
	slog.Info("cast group stream", "group", m.group, "stream", s.Stream, "rate", s.SampleRate,
		"origin", s.Origin)
}

func percent(level float32) int {
	return int(math.Round(float64(min(max(level, 0), 1)) * 100))
}

func (m *Member) report(v Volume) {
	m.mu.Lock()
	told := m.told
	m.mu.Unlock()
	if told != nil && told.Muted == v.Muted && percent(told.Level) == percent(v.Level) {
		return
	}
	slog.Debug("cast group reported", "group", m.group, "level", v.Level, "muted", v.Muted)
	m.send(v.Marshal())
}

func (m *Member) send(body []byte) {
	m.sending.Lock()
	defer m.sending.Unlock()
	if m.conn == nil {
		return
	}
	if err := WriteFrame(m.conn, body); err != nil {
		slog.Debug("cast group send", "group", m.group, "err", err)
	}
}

func (m *Member) sound() {
	m.mu.Lock()
	stopped := m.decoder != nil && m.timeline != nil && !m.playing
	if stopped {
		m.playing = true
	}
	timeline := m.timeline
	m.mu.Unlock()
	if !stopped {
		return
	}
	m.cfg.Output.Flush()
	m.cfg.Output.Use(timeline)
	m.open()
	slog.Info("cast group sounding again", "group", m.group)
}

func (m *Member) open() {
	out := m.cfg.Output
	if err := out.Open(timed.Rate, timed.Channels, timed.Bits); err != nil {
		slog.Warn("cast group output", "err", err)
		return
	}
	m.cfg.Arbitration.Took(out)
	if m.cfg.Media != nil {
		m.cfg.Media.Began(m)
	}
}

func (m *Member) left() {
	m.ended()
	m.mu.Lock()
	m.leader, m.clock, m.timeline = netip.Addr{}, nil, nil
	m.mu.Unlock()
}

func (m *Member) ended() {
	m.quiet()
	m.mu.Lock()
	m.shown = showing{}
	m.mu.Unlock()
	if m.cfg.Media != nil {
		m.cfg.Media.Ended(m)
		m.cfg.Media.Release(m)
	}
}

func (m *Member) quiet() bool {
	m.mu.Lock()
	was := m.playing
	m.playing = false
	m.mu.Unlock()
	if was {
		m.cfg.Output.Close()
		m.cfg.Arbitration.Gave(m.cfg.Output)
	}
	return was
}

type link struct {
	ctx    context.Context
	at     netip.AddrPort
	clock  *Sync
	cancel context.CancelFunc
}

func (l *link) syncing() {
	if l.cancel != nil || l.ctx == nil {
		return
	}
	ctx, cancel := context.WithCancel(l.ctx)
	l.cancel = cancel
	safe.Go("cast group time sync", func() { syncWith(ctx, l.at, l.clock) })
}

func (l *link) idle() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
}

func syncWith(ctx context.Context, leader netip.AddrPort, clock *Sync) {
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(leader))
	if err != nil {
		slog.Warn("cast group time sync", "err", err)
		return
	}
	defer conn.Close()
	safe.Go("cast group time sync read", func() {
		buf := make([]byte, 64)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			if err := clock.Reply(
				buf[:n],
				time.Now(),
			); err != nil &&
				!errors.Is(err, ErrNotSyncReply) {
				slog.Debug("cast group time sync reply", "err", err)
			}
		}
	})
	tick := time.NewTicker(syncEvery)
	defer tick.Stop()
	for {
		if _, err := conn.Write(clock.Request(time.Now())); err != nil {
			slog.Debug("cast group time sync send", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (m *Member) Packet(b []byte, now time.Time) error {
	p, err := ParsePacket(b)
	if err != nil {
		return err
	}
	frame, err := m.keys.Open(p)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.decoder == nil || m.timeline == nil {
		return ErrNoKey
	}
	if !m.playing {
		return errQuiet
	}
	if !m.timeline.Synced() {
		return errNotSynced
	}
	n, err := m.decoder.DecodeToInt16(frame, m.pcm)
	if err != nil {
		return fmt.Errorf("castgroups: opus: %w", err)
	}
	pcm := m.pcm[:n*timed.Channels]
	if m.gain < 1 {
		for i, v := range pcm {
			pcm[i] = int16(float32(v) * m.gain)
		}
	}
	at := Extend(p.Time, time.Duration(m.timeline.Now())*time.Microsecond)
	m.cfg.Output.Write(int64(at/time.Microsecond), pcm)
	return nil
}

var (
	errNotSynced = errors.New("castgroups: leader clock not known yet")
	errQuiet     = errors.New("castgroups: another source has the speaker")
)

type syncClock struct{ s *Sync }

func (c syncClock) Local(server int64) time.Time {
	t, ok := c.s.Local(time.Duration(server) * time.Microsecond)
	if !ok {
		return time.Now()
	}
	return t
}

func (c syncClock) Now() int64 {
	l, _ := c.s.Leader(time.Now())
	return int64(l / time.Microsecond)
}

func (c syncClock) Synced() bool {
	_, ok := c.s.Leader(time.Now())
	return ok
}

type streamClock struct{ origin time.Time }

func (c streamClock) Local(stream int64) time.Time {
	return c.origin.Add(time.Duration(stream) * time.Microsecond)
}

func (c streamClock) Now() int64 { return time.Since(c.origin).Microseconds() }

func (streamClock) Synced() bool { return true }
