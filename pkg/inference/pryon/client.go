// Package pryon runs Amazon's on-device Pryon wake word engine in a helper process and lists its keyword models.
package pryon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ygelfand/libcountertop/pkg/runtime/payload"
	"github.com/ygelfand/libcountertop/pkg/runtime/service"
)

const (
	readyWait = 20 * time.Second
	loadWait  = 20 * time.Second
)

type Options struct {
	Helper  string
	Library string
}

type Client struct {
	opts     Options
	detected func(Detection)
	stop     context.CancelFunc
	finished chan struct{}
	first    chan error
	report   sync.Once

	writing sync.Mutex

	mu      sync.Mutex
	conn    *os.File
	gone    chan struct{}
	loads   map[string]load
	waiting map[string]chan int32
}

type load struct {
	manifest string
	aux      string
}

func Start(o Options, detected func(Detection)) (*Client, error) {
	if o.Helper == "" || o.Library == "" {
		return nil, errors.New("pryon: no helper or library")
	}
	ctx, stop := context.WithCancel(context.Background())
	c := &Client{
		opts:     o,
		detected: detected,
		stop:     stop,
		finished: make(chan struct{}),
		first:    make(chan error, 1),
		loads:    map[string]load{},
		waiting:  map[string]chan int32{},
	}
	go func() {
		defer close(c.finished)
		_ = service.Keep(ctx, "pryon", c.session)
	}()
	if err := <-c.first; err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) started(err error) {
	c.report.Do(func() { c.first <- err })
}

func (c *Client) session(ctx context.Context) error {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		c.started(err)
		return fmt.Errorf("pryon: socketpair: %w", err)
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	ours := os.NewFile(uintptr(fds[0]), "pryon")
	theirs := os.NewFile(uintptr(fds[1]), "pryon-helper")

	proc, err := payload.Start(payload.Command{
		Path:  c.opts.Helper,
		Args:  []string{c.opts.Library},
		Files: []*os.File{theirs},
		Log:   "pryon helper",
		Env:   []string{"LD_LIBRARY_PATH=" + filepath.Dir(c.opts.Library)},
	})
	theirs.Close()
	if err != nil {
		ours.Close()
		c.started(err)
		return fmt.Errorf("pryon: %w", err)
	}
	end := func() {
		ours.Close()
		proc.Stop()
	}
	defer context.AfterFunc(ctx, end)()
	slow := time.AfterFunc(readyWait, end)
	first, err := readMessage(ours)
	slow.Stop()
	if err == nil {
		err = checkReady(first)
	}
	if err != nil {
		end()
		err = errors.Join(err, proc.Wait())
		c.started(err)
		if errors.Is(err, errVersion) {
			return service.Permanent(err)
		}
		return fmt.Errorf("pryon: the helper never became ready: %w", err)
	}
	slog.Info("pryon helper ready", "library", c.opts.Library)

	gone := make(chan struct{})
	c.mu.Lock()
	c.conn, c.gone = ours, gone
	loads := maps.Clone(c.loads)
	c.mu.Unlock()
	c.started(nil)
	go c.reload(ours, gone, loads)

	err = c.read(ours)

	c.mu.Lock()
	c.conn, c.gone = nil, nil
	close(gone)
	c.mu.Unlock()
	end()
	if exit := proc.Wait(); exit != nil {
		err = exit
	}
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("pryon: the helper exited: %w", err)
}

func (c *Client) reload(conn *os.File, gone chan struct{}, loads map[string]load) {
	for id, l := range loads {
		if err := c.load(conn, gone, id, l); err != nil {
			slog.Error("reloading a pryon wake word failed", "id", id, "err", err)
		}
	}
}

func (c *Client) read(conn *os.File) error {
	for {
		m, err := readMessage(conn)
		if err != nil {
			return err
		}
		switch m.kind {
		case msgLoaded:
			l, err := loadedOf(m)
			if err != nil {
				slog.Warn("pryon load reply dropped", "err", err)
				continue
			}
			c.mu.Lock()
			if ch, ok := c.waiting[l.id]; ok {
				ch <- l.status
				delete(c.waiting, l.id)
			}
			c.mu.Unlock()
		case msgDetected:
			d, err := detectedOf(m)
			if err != nil {
				slog.Warn("pryon detection dropped", "err", err)
				continue
			}
			if c.detected != nil {
				c.detected(d)
			}
		case msgFailed:
			slog.Warn("pryon helper error", "err", string(m.payload))
		}
	}
}

func (c *Client) send(conn *os.File, kind uint32, payload []byte) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	return writeMessage(conn, kind, payload)
}

func (c *Client) current() (*os.File, chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn, c.gone
}

func (c *Client) Load(id, manifest, aux string) error {
	l := load{manifest: manifest, aux: aux}
	c.mu.Lock()
	c.loads[id] = l
	conn, gone := c.conn, c.gone
	c.mu.Unlock()
	if conn == nil {
		return nil
	}
	err := c.load(conn, gone, id, l)
	if err != nil && !errors.Is(err, errStopped) {
		c.mu.Lock()
		delete(c.loads, id)
		c.mu.Unlock()
		return err
	}
	return nil
}

var errStopped = errors.New("the helper stopped")

func (c *Client) load(conn *os.File, gone chan struct{}, id string, l load) error {
	reply := make(chan int32, 1)
	c.mu.Lock()
	c.waiting[id] = reply
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()
	if err := c.send(conn, msgLoad, loadPayload(id, l.manifest, l.aux)); err != nil {
		return fmt.Errorf("pryon: load %s: %w", id, errStopped)
	}
	select {
	case status := <-reply:
		if status != 0 {
			return fmt.Errorf("pryon: load %s refused (%d)", id, status)
		}
		return nil
	case <-gone:
		return fmt.Errorf("pryon: load %s: %w", id, errStopped)
	case <-time.After(loadWait):
		return fmt.Errorf("pryon: load %s timed out", id)
	}
}

func (c *Client) Unload(id string) {
	c.mu.Lock()
	delete(c.loads, id)
	c.mu.Unlock()
	conn, _ := c.current()
	if conn == nil {
		return
	}
	if err := c.send(conn, msgUnload, []byte(id)); err != nil {
		slog.Debug("pryon unload failed", "id", id, "err", err)
	}
}

func (c *Client) Push(samples []int16) error {
	conn, _ := c.current()
	if conn == nil {
		return errStopped
	}
	return c.send(conn, msgAudio, pcm(samples))
}

func (c *Client) Alive() bool {
	conn, _ := c.current()
	return conn != nil
}

func (c *Client) Close() {
	c.stop()
	<-c.finished
}
