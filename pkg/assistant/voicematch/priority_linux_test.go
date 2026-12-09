package voicematch

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ygelfand/libcountertop/pkg/runtime/background"
)

func niceOf(t *testing.T, tid int) int {
	t.Helper()
	b, err := os.ReadFile("/proc/self/task/" + strconv.Itoa(tid) + "/stat")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+2:]))
	n, err := strconv.Atoi(fields[16])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestATurnsVoiceIsMatchedAheadOfBackgroundWork(t *testing.T) {
	s := newService(t)
	var on []*background.Pool
	s.print = func(p *background.Pool, _ []int16) ([]float32, error) {
		on = append(on, p)
		return []float32{1}, nil
	}

	if _, err := s.turn().Embed(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Embed(nil); err != nil {
		t.Fatal(err)
	}

	if len(on) != 2 || on[0] != s.urgent || on[1] != s.pool || s.urgent == s.pool {
		t.Fatalf("a turn's match and an enrolment take ran on %v, want urgent then pool", on)
	}
	var waited, idle int
	s.urgent.Run(func() { waited = niceOf(t, unix.Gettid()) })
	s.pool.Run(func() { idle = niceOf(t, unix.Gettid()) })
	if waited != 0 || idle != nice {
		t.Errorf("nice: a turn's match %d, want 0; background %d, want %d", waited, idle, nice)
	}
}
