package castgroups

import (
	"bytes"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/timed"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

func TestFollowingWaitsForRun(t *testing.T) {
	g := NewGroups(Config{})
	g.Follow([]cast.MultizoneGroup{{UUID: testGroup, Name: "kitchen"}})
	if len(g.members) != 0 {
		t.Errorf("members started before run: %d", len(g.members))
	}
	if len(g.want) != 1 || g.want[0].UUID != testGroup {
		t.Errorf("wanted %v", g.want)
	}
}

func TestAudioGoesToTheMemberWhoseLeaderSentIt(t *testing.T) {
	g := NewGroups(Config{})
	a, b := NewMember("a", time.Now(), Config{}), NewMember("b", time.Now(), Config{})
	a.leader = netip.MustParseAddr("10.0.0.4")
	b.leader = netip.MustParseAddr("10.0.0.5")
	g.members["a"] = running{m: a, cancel: func() {}}
	g.members["b"] = running{m: b, cancel: func() {}}
	if got := g.from(netip.MustParseAddr("10.0.0.5")); got != b {
		t.Errorf("packet went to %v", got)
	}
	if got := g.from(netip.MustParseAddr("10.0.0.9")); got != nil {
		t.Errorf("stranger's packet went to %v", got)
	}
}

func TestAudioFromAnUnknownLeaderAddressFindsItsGroupByStream(t *testing.T) {
	g := NewGroups(Config{})
	out := timed.NewOutput("cast group", outSink{time.Now()})
	epoch := time.Now().Add(-time.Hour)
	m := NewMember("a", epoch, Config{Output: out, Arbitration: &turns{}})
	m.leader = netip.MustParseAddr("fd00::1")
	m.started(
		Start{Stream: 2, Key: keyA, Origin: time.Since(epoch) - 10*time.Second},
		NewSync(time.Now()),
	)
	g.members["a"] = running{m: m, cancel: func() {}}

	other := netip.MustParseAddr("fd00::99")
	playAt := uint32(11 * time.Second / time.Microsecond)
	silence := []byte{0xfc, 0xff, 0xfe}
	if err := g.deliver(
		other,
		sealFrame(t, keyA, 2, 0, 1, playAt, silence),
		time.Now(),
	); err != nil {
		t.Fatalf("delivery from the leader's other address: %v", err)
	}
	if g.from(other) != m {
		t.Error("the leader's other address was not remembered")
	}
	if got := out.QueuedMs(); got != 20 {
		t.Errorf("queued %d ms, want 20", got)
	}
	if err := g.deliver(
		other,
		sealFrame(t, keyA, 7, 0, 2, playAt, silence),
		time.Now(),
	); err == nil {
		t.Error("a stream no group carries was accepted")
	}
}

func TestAVolumeChangeIsReportedToEveryConnectedLeader(t *testing.T) {
	g := NewGroups(Config{})
	connected := NewMember("a", time.Now(), Config{})
	idle := NewMember("b", time.Now(), Config{})
	var sent bytes.Buffer
	connected.conn = &sent
	g.members["a"] = running{m: connected, cancel: func() {}}
	g.members["b"] = running{m: idle, cancel: func() {}}

	g.Report(0.4, false)

	body, err := ReadFrame(&sent)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseControl(body)
	if err != nil || c.Volume == nil || c.Volume.Level != 0.4 || c.Volume.Muted {
		t.Errorf("reported %+v %v", c.Volume, err)
	}
}

func TestALevelTheLeaderSetIsNotReportedBack(t *testing.T) {
	var applied []float32
	m := NewMember("a", time.Now(), Config{
		Volume: func(level float32, _ bool) { applied = append(applied, level) },
	})
	var sent bytes.Buffer
	m.conn = &sent

	m.handle(Control{Volume: &Volume{Level: 1.0625}}, nil)
	m.report(Volume{Level: 1})
	m.handle(Control{Volume: &Volume{Level: 0.0651}}, nil)
	m.report(Volume{Level: 0.07})
	if sent.Len() != 0 {
		t.Errorf("echoed the leader's level back")
	}
	if len(applied) != 2 || applied[0] != 1 {
		t.Errorf("applied %v, want 1 then 0.0651", applied)
	}

	m.report(Volume{Level: 0.12})
	body, err := ReadFrame(&sent)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseControl(body)
	if err != nil || c.Volume == nil || c.Volume.Level != 0.12 {
		t.Errorf("a local change reported %+v %v", c.Volume, err)
	}
}

func TestTimeSyncIsAnsweredOnTheGroupsClock(t *testing.T) {
	g := NewGroups(Config{})
	g.epoch = time.Now().Add(-time.Hour)
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go g.answer(conn)
	t.Cleanup(func() { _ = conn.Close() })

	asker, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer asker.Close()
	s := NewSync(time.Now())
	if _, err := asker.Write(s.Request(time.Now())); err != nil {
		t.Fatal(err)
	}
	_ = asker.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, err := asker.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Reply(buf[:n], time.Now()); err != nil {
		t.Fatal(err)
	}
	theirs, _ := s.Leader(time.Now())
	if diff := theirs - time.Since(
		g.epoch,
	); diff > 50*time.Millisecond ||
		diff < -50*time.Millisecond {
		t.Errorf("answered clock off by %v", diff)
	}
}
