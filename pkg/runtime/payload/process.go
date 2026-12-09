package payload

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/runtime/oom"
)

type Command struct {
	Path   string
	Args   []string
	Dir    string
	Env    []string
	Files  []*os.File
	Log    string
	Mounts []Mount

	OOMScore int
}

type Process struct {
	cmd    *exec.Cmd
	logged sync.WaitGroup

	// gone is closed once the helper has exited, which lets go of the thread that started it.
	gone   chan struct{}
	waited sync.Once

	mu     sync.Mutex
	exited bool
}

func Start(c Command) (*Process, error) {
	path, args, attr := c.Path, c.Args, attrs()
	if len(c.Mounts) > 0 {
		var err error
		if path, args, attr, err = isolated(c); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	cmd.ExtraFiles = c.Files
	cmd.SysProcAttr = attr
	p := &Process{cmd: cmd, gone: make(chan struct{})}
	if c.Log == "" {
		cmd.Stderr = os.Stderr
		if err := p.begin(); err != nil {
			return nil, fmt.Errorf("start %s: %w", c.Path, err)
		}
		p.score(c.OOMScore)
		return p, nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", c.Path, err)
	}
	cmd.Stdout, cmd.Stderr = w, w
	err = p.begin()
	w.Close()
	if err != nil {
		r.Close()
		return nil, fmt.Errorf("start %s: %w", c.Path, err)
	}
	p.score(c.OOMScore)
	p.logged.Go(func() { logLines(c.Log, r) })
	return p, nil
}

// begin starts the helper from a thread of its own that stays until the helper has exited. The
// kernel ends a helper when the thread that started it exits, and Go ends a thread whose goroutine
// returns locked to it, so a helper started from a borrowed thread dies with that thread. The
// thread is let go by Wait.
func (p *Process) begin() error {
	started := make(chan error)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := p.cmd.Start()
		started <- err
		if err == nil {
			<-p.gone
		}
	}()
	return <-started
}

func (p *Process) score(n int) {
	if n == 0 {
		return
	}
	if err := oom.Set(p.cmd.Process.Pid, n); err != nil {
		slog.Warn(
			"a helper's out-of-memory priority could not be set",
			"path",
			p.cmd.Path,
			"err",
			err,
		)
	}
}

func (p *Process) Signal(sig os.Signal) error { return p.cmd.Process.Signal(sig) }

func (p *Process) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.exited {
		killGroup(p.cmd.Process)
	}
}

func (p *Process) Wait() error {
	err := p.cmd.Wait()
	p.waited.Do(func() { close(p.gone) })
	p.mu.Lock()
	p.exited = true
	killGroup(p.cmd.Process)
	p.mu.Unlock()
	p.logged.Wait()
	return err
}

var escape = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func logLines(tag string, r io.ReadCloser) {
	defer r.Close()
	s := bufio.NewScanner(r)
	for s.Scan() {
		slog.Debug(tag, "line", escape.ReplaceAllString(s.Text(), ""))
	}
	if err := s.Err(); err != nil && !errors.Is(err, os.ErrClosed) {
		slog.Debug(tag+" log ended", "err", err)
	}
}
