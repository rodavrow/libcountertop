package hci

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/pair"
)

type Classic interface {
	Event(pair.Event) ([]pair.Command, error)

	Data(handle uint16, pdu []byte) ([][]byte, error)

	Gone(handle uint16)
}

type Sends interface {
	Sending(send func(handle uint16, pdu []byte) error)
}

const awake = time.Second

const queued = 64

type outbound struct {
	raw []byte

	handle Handle
	pdu    []byte
}

type lane struct {
	out  chan []byte
	stop context.CancelFunc
}

type lanes struct {
	ctx      context.Context
	s        *Session
	workers  *sync.WaitGroup
	commands chan []byte

	mu    sync.Mutex
	links map[Handle]lane
}

func newLanes(ctx context.Context, s *Session, workers *sync.WaitGroup) *lanes {
	l := &lanes{
		ctx:      ctx,
		s:        s,
		workers:  workers,
		commands: make(chan []byte, queued),
		links:    map[Handle]lane{},
	}
	workers.Go(l.commanding)
	return l
}

func (l *lanes) commanding() {
	for {
		select {
		case <-l.ctx.Done():
			return
		case raw := <-l.commands:
			if _, err := l.s.Write(raw); err != nil {
				slog.Warn("bluetooth writing a command", "err", err)
			}
		}
	}
}

func (l *lanes) post(o outbound) error {
	if o.raw != nil {
		select {
		case l.commands <- o.raw:
			return nil
		case <-l.ctx.Done():
			return l.ctx.Err()
		default:
			return fmt.Errorf("ble: %d commands already waiting to go out", queued)
		}
	}
	link := l.link(o.handle)
	select {
	case link.out <- o.pdu:
		return nil
	case <-l.ctx.Done():
		return l.ctx.Err()
	default:
		return fmt.Errorf("ble: %d things already waiting to go out to %#04x", queued, o.handle)
	}
}

func (l *lanes) link(h Handle) lane {
	l.mu.Lock()
	defer l.mu.Unlock()
	if link, ok := l.links[h]; ok {
		return link
	}
	ctx, stop := context.WithCancel(l.ctx)
	link := lane{out: make(chan []byte, queued), stop: stop}
	l.links[h] = link
	l.workers.Go(func() { l.writing(ctx, h, link.out) })
	return link
}

func (l *lanes) writing(ctx context.Context, h Handle, out <-chan []byte) {
	for {
		select {
		case <-ctx.Done():
			return
		case pdu := <-out:
			if err := l.s.Send(ctx, h, pdu); err != nil && ctx.Err() == nil {
				slog.Warn("bluetooth writing data", "handle", h, "err", err)
			}
		}
	}
}

func (l *lanes) waiting(h Handle) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if link, ok := l.links[h]; ok {
		return len(link.out)
	}
	return 0
}

func (l *lanes) gone(h Handle) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if link, ok := l.links[h]; ok {
		link.stop()
		delete(l.links, h)
	}
}

func Serve(ctx context.Context, s *Session, on Classic) error {
	got, release := s.Take(s.classicWants)
	defer release()

	if _, _, err := s.pools(); err != nil {
		return err
	}

	ctx, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { stop(); workers.Wait() }()

	out := newLanes(ctx, s, &workers)
	s.acl.mu.Lock()
	s.acl.lanes = out
	s.acl.mu.Unlock()
	defer func() {
		s.acl.mu.Lock()
		s.acl.lanes = nil
		s.acl.mu.Unlock()
	}()

	if speaks, ok := on.(Sends); ok {
		speaks.Sending(func(handle uint16, pdu []byte) error {
			return out.post(outbound{handle: Handle(handle), pdu: pdu})
		})
		defer speaks.Sending(nil)
	}

	parts := newReassembler()

	for {
		var g packet
		select {
		case <-ctx.Done():
			return nil
		case have, ok := <-got:
			if !ok {
				return fmt.Errorf("ble: serving: %w", s.Err())
			}
			g = have
		}

		if g.kind == typeACL {
			if err := carry(on, parts, out, g.acl); err != nil {
				slog.Warn("bluetooth data", "err", err)
			}
			continue
		}

		if err := answer(on, parts, out, g.event); err != nil {
			slog.Warn("bluetooth event", "code", g.event.Code, "err", err)
		}
	}
}

func answer(on Classic, parts *reassembler, out *lanes, e event) error {
	if e.Code == pair.EventDisconnectionComplete {
		if h, ok := pair.Handle(e.Params); ok {
			parts.forget(Handle(h))
			out.gone(Handle(h))
			on.Gone(h)
		}
	}

	said, err := on.Event(pair.Event{Code: e.Code, Params: e.Params})
	if err != nil {
		return err
	}

	for _, c := range said {
		cmd, err := command(c.Opcode, c.Params...)
		if err != nil {
			return err
		}
		if err := out.post(outbound{raw: cmd}); err != nil {
			return fmt.Errorf("sending %s: %w", c, err)
		}
	}
	return nil
}

func carry(on Classic, parts *reassembler, out *lanes, a aclPacket) error {
	pdu, err := parts.add(a)
	if err != nil {
		return err
	}
	if pdu == nil {
		return nil
	}

	said, err := on.Data(uint16(a.Handle), pdu)
	if err != nil {
		return err
	}

	for _, reply := range said {
		if err := out.post(outbound{handle: a.Handle, pdu: reply}); err != nil {
			return err
		}
	}
	return nil
}

func buffers(s *Session) (size, total int, err error) {
	said, err := s.Command(hciReadBufferSize)
	if err != nil {
		return 0, 0, err
	}
	return parseBufferSize(said)
}
