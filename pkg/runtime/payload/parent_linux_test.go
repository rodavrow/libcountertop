package payload

import (
	"runtime"
	"testing"
	"time"
)

// The kernel ends a helper when the thread that started it exits, not when the process does, and
// Go ends a thread whose goroutine returns still locked to it. A helper must outlive both.
func TestRegressionAHelperOutlivesTheThreadThatStartedIt(t *testing.T) {
	started := make(chan *Process, 1)
	go func() {
		runtime.LockOSThread()
		p, err := Start(Command{Path: "/bin/sleep", Args: []string{"30"}})
		if err != nil {
			t.Error(err)
		}
		started <- p
	}()
	p := <-started
	if p == nil {
		t.FailNow()
	}
	exited := make(chan error, 1)
	go func() { exited <- p.Wait() }()

	select {
	case err := <-exited:
		t.Fatalf("the helper ended with its starting thread: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	p.Stop()
	if err := <-exited; err == nil {
		t.Error("the stopped helper exited cleanly, want it killed")
	}
}
