package castgroups

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/ygelfand/libcountertop/pkg/audio/background"
	"github.com/ygelfand/libcountertop/pkg/audio/timed"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

func selfSigned(t *testing.T, name string) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

type fakeLeader struct {
	addr   netip.AddrPort
	conns  chan *tls.Conn
	origin time.Time
	offset time.Duration
}

func (l *fakeLeader) clock() time.Duration { return time.Since(l.origin) + l.offset }

func newFakeLeader(t *testing.T) *fakeLeader {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{selfSigned(t, "leader")},
		ClientAuth:   tls.RequireAnyClientCert,
		MaxVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	addr := netip.MustParseAddrPort(ln.Addr().String())
	udp, err := net.ListenPacket("udp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = udp.Close() })
	l := &fakeLeader{
		addr:   addr,
		conns:  make(chan *tls.Conn, 1),
		origin: time.Now(),
		offset: 47926 * time.Second,
	}
	go func() {
		buf := make([]byte, 64)
		for {
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			if r, ok := Respond(buf[:n], l.clock()); ok {
				_, _ = udp.WriteTo(r, from)
			}
		}
	}()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		l.conns <- c.(*tls.Conn)
	}()
	return l
}

type outSink struct{ origin time.Time }

func (outSink) Attach(timed.Renderer) {}
func (s outSink) FrameAt(t time.Time) uint64 {
	return uint64(t.Sub(s.origin) * timed.Rate / time.Second)
}

type turns struct {
	mu         sync.Mutex
	took, gave int
}

func (a *turns) Took(background.Producer) { a.mu.Lock(); a.took++; a.mu.Unlock() }
func (a *turns) Gave(background.Producer) { a.mu.Lock(); a.gave++; a.mu.Unlock() }

func (a *turns) counts() (int, int) { a.mu.Lock(); defer a.mu.Unlock(); return a.took, a.gave }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func helloFields(t *testing.T, frame []byte) map[protowire.Number]field {
	t.Helper()
	out := map[protowire.Number]field{}
	err := walk(frame, func(num protowire.Number, f field) error {
		if num == fieldHello {
			return walk(f.bytes, func(n protowire.Number, g field) error {
				out[n] = g
				return nil
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func startFrame(stream uint32, key []byte) []byte {
	var s []byte
	s = protowire.AppendTag(s, 1, protowire.VarintType)
	s = protowire.AppendVarint(s, uint64(stream))
	s = protowire.AppendTag(s, 6, protowire.VarintType)
	s = protowire.AppendVarint(s, timed.Rate)
	s = appendBytes(s, 10, key)
	return appendBytes(nil, fieldStart, s)
}

func TestAMemberFollowsALeaderFromHelloToPause(t *testing.T) {
	leader := newFakeLeader(t)
	client := selfSigned(t, "member")
	origin := time.Now()
	out := timed.NewOutput("cast group", outSink{origin})
	arb := &turns{}
	m := NewMember(testGroup, time.Now(), Config{
		Identity: func() Identity {
			return Identity{Name: "athena", UDN: testUDN, CloudID: testCloud, Volume: 0.5}
		},
		Certificate: func(context.Context) (tls.Certificate, error) { return client, nil },
		Output:      out,
		Arbitration: arb,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.follow(ctx, leader.addr) }()

	var conn *tls.Conn
	select {
	case conn = <-leader.conns:
	case <-time.After(5 * time.Second):
		t.Fatal("member never connected")
	}
	if err := conn.Handshake(); err != nil {
		t.Fatal(err)
	}
	if len(conn.ConnectionState().PeerCertificates) == 0 {
		t.Fatal("member sent no certificate")
	}
	first, err := ReadFrame(conn)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseControl(first)
	if err != nil || c.Connect == nil || c.Connect.Group != testGroup || !c.Connect.LeaderTimeSync {
		t.Fatalf("first frame is not Connect for the group: %x %+v %v", first, c.Connect, err)
	}
	body, err := ReadFrame(conn)
	if err != nil {
		t.Fatal(err)
	}
	h := helloFields(t, body)
	want := map[protowire.Number]string{1: testGroup, 3: "athena", 4: testUDN, 8: testCloud}
	for n, s := range want {
		if string(h[n].bytes) != s {
			t.Errorf("hello field %d = %q, want %q", n, h[n].bytes, s)
		}
	}
	if h[2].varint != AudioPort {
		t.Errorf("hello audio port %d", h[2].varint)
	}
	if h[11].varint != cast.ZonePort {
		t.Errorf("hello time sync port %d", h[11].varint)
	}

	if err := WriteFrame(conn, startFrame(20, keyA)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the stream to start", func() bool { took, _ := arb.counts(); return took == 1 })
	eventually(t, "the leader clock", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, ok := m.clock.Leader(time.Now())
		return ok
	})

	m.mu.Lock()
	estimate, _ := m.clock.Leader(time.Now())
	m.mu.Unlock()
	if diff := estimate - leader.clock(); diff > 50*time.Millisecond ||
		diff < -50*time.Millisecond {
		t.Errorf("leader clock off by %v", diff)
	}

	playAt := uint32((leader.clock() + time.Second) / time.Microsecond)
	silence := []byte{0xfc, 0xff, 0xfe}
	if err := m.Packet(sealFrame(t, keyA, 20, 0, 1, playAt, silence), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := out.QueuedMs(); got != 20 {
		t.Errorf("queued %d ms after one frame, want 20", got)
	}

	if err := WriteFrame(conn, []byte{0x32, 0x00}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "pause to be handled", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.shown.state == "PAUSED"
	})
	if got := out.QueuedMs(); got != 20 {
		t.Errorf("queued %d ms after pause, want the paused audio kept", got)
	}

	if err := WriteFrame(conn, []byte{0x2a, 0x00}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "stop to flush", func() bool { return out.QueuedMs() == 0 })

	_ = conn.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Error("losing the leader was not an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("member did not notice the leader left")
	}
	if took, gave := arb.counts(); took != 1 || gave != 1 {
		t.Errorf("took %d gave %d", took, gave)
	}
	if _, ok := m.Leader(); ok {
		t.Error("leader still set after leaving")
	}
}

func TestAStreamWithAnOriginPlaysOnTheMembersClock(t *testing.T) {
	out := timed.NewOutput("cast group", outSink{time.Now()})
	epoch := time.Now().Add(-time.Hour)
	m := NewMember(testGroup, epoch, Config{Output: out, Arbitration: &turns{}})
	origin := time.Since(epoch) - 10*time.Second
	m.started(Start{Stream: 2, Key: keyA, Origin: origin}, NewSync(time.Now()))

	playAt := uint32(11 * time.Second / time.Microsecond)
	if err := m.Packet(
		sealFrame(t, keyA, 2, 0, 1, playAt, []byte{0xfc, 0xff, 0xfe}),
		time.Now(),
	); err != nil {
		t.Fatal(err)
	}
	if got := out.QueuedMs(); got != 20 {
		t.Errorf("queued %d ms, want 20", got)
	}
}

func TestAPacketBeforeTheStreamStartsIsRefused(t *testing.T) {
	m := NewMember(
		testGroup,
		time.Now(),
		Config{Output: timed.NewOutput("cast group", outSink{time.Now()})},
	)
	if err := m.Packet(sealFrame(t, keyA, 20, 0, 1, 0, []byte{0xfc}), time.Now()); err == nil {
		t.Error("packet accepted without a stream")
	}
}
