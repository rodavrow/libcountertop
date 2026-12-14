package castgroups

import (
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

var syncStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestARequestCarriesOurClockInMicroseconds(t *testing.T) {
	s := NewSync(syncStart)
	p := s.Request(syncStart.Add(1500 * time.Millisecond))
	if len(p) != 20 || binary.BigEndian.Uint16(p) != 1 {
		t.Fatalf("request %x", p)
	}
	if got := binary.BigEndian.Uint64(p[4:]); got != 1_500_000 {
		t.Errorf("t1 %d", got)
	}
	if binary.BigEndian.Uint64(p[12:]) != 0 {
		t.Errorf("t2 not zero: %x", p)
	}
}

func exchange(
	t *testing.T,
	s *Sync,
	sent time.Time,
	out, back time.Duration,
	offset time.Duration,
) {
	t.Helper()
	req := s.Request(sent)
	leaderAtReceipt := sent.Sub(syncStart) + out + offset
	rep, ok := Respond(req, leaderAtReceipt)
	if !ok {
		t.Fatal("leader refused the request")
	}
	if err := s.Reply(rep, sent.Add(out+back)); err != nil {
		t.Fatal(err)
	}
}

func TestTheLeaderClockFollowsFromASymmetricExchange(t *testing.T) {
	s := NewSync(syncStart)
	offset := 47926 * time.Second
	exchange(t, s, syncStart.Add(time.Second), 2*time.Millisecond, 2*time.Millisecond, offset)
	now := syncStart.Add(3 * time.Second)
	got, ok := s.Leader(now)
	if !ok {
		t.Fatal("no estimate")
	}
	if want := now.Sub(syncStart) + offset; got != want {
		t.Errorf("leader %v want %v", got, want)
	}
	if rtt, _ := s.RoundTrip(); rtt != 4*time.Millisecond {
		t.Errorf("rtt %v", rtt)
	}
}

func TestTheShortestRoundTripWins(t *testing.T) {
	s := NewSync(syncStart)
	offset := 10 * time.Second
	exchange(t, s, syncStart.Add(time.Second), 40*time.Millisecond, 2*time.Millisecond, offset)
	exchange(t, s, syncStart.Add(2*time.Second), time.Millisecond, time.Millisecond, offset)
	exchange(t, s, syncStart.Add(3*time.Second), 2*time.Millisecond, 30*time.Millisecond, offset)
	now := syncStart.Add(4 * time.Second)
	got, _ := s.Leader(now)
	if want := now.Sub(syncStart) + offset; got != want {
		t.Errorf("leader %v want %v", got, want)
	}
}

func TestOldSamplesLeaveTheWindow(t *testing.T) {
	s := NewSync(syncStart)
	exchange(t, s, syncStart.Add(time.Second), time.Microsecond, time.Microsecond, time.Second)
	for i := range syncWindow {
		exchange(
			t,
			s,
			syncStart.Add(time.Duration(2+i)*time.Second),
			time.Millisecond,
			time.Millisecond,
			2*time.Second,
		)
	}
	now := syncStart.Add(time.Minute)
	got, _ := s.Leader(now)
	if want := now.Sub(syncStart) + 2*time.Second; got != want {
		t.Errorf("leader %v want %v", got, want)
	}
}

func TestLeaderTimesMapBackToLocalTimes(t *testing.T) {
	s := NewSync(syncStart)
	exchange(t, s, syncStart.Add(time.Second), time.Millisecond, time.Millisecond, 5*time.Hour)
	at := syncStart.Add(10 * time.Second)
	leader, _ := s.Leader(at)
	local, ok := s.Local(leader)
	if !ok || !local.Equal(at) {
		t.Errorf("local %v want %v", local, at)
	}
}

func TestNoEstimateBeforeTheFirstReply(t *testing.T) {
	s := NewSync(syncStart)
	if _, ok := s.Leader(syncStart); ok {
		t.Error("estimate without replies")
	}
	if _, ok := s.Local(time.Second); ok {
		t.Error("local time without replies")
	}
}

func TestOnlyRepliesAreTaken(t *testing.T) {
	s := NewSync(syncStart)
	req := s.Request(syncStart)
	if err := s.Reply(req, syncStart); !errors.Is(err, ErrNotSyncReply) {
		t.Errorf("request taken as reply: %v", err)
	}
	if err := s.Reply([]byte{0, 2}, syncStart); !errors.Is(err, ErrNotSyncReply) {
		t.Errorf("short packet taken: %v", err)
	}
	if _, ok := Respond([]byte{1, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2}, 0); ok {
		t.Error("leader answered a non-request")
	}
}
