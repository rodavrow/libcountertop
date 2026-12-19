package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Ranged struct {
	client *http.Client
	url    string
	chunk  int64
	ahead  int
	window int64
	parent context.Context
	ask    Ask
	renew  func(ctx context.Context) (string, error)
	rate   int64
	lead   time.Duration
	retry  time.Duration

	moved  chan struct{}
	mu     sync.Mutex
	cancel context.CancelFunc
	chunks chan piece
	cur    []byte
	pos    int64
	size   int64
	closed bool
}

type piece struct {
	data []byte
	err  error
}

type Ask func(req *http.Request)

type Chunks struct {
	Size  int64
	Ahead int

	Ask Ask

	Renew func(ctx context.Context) (string, error)

	Rate  int64
	Lead  time.Duration
	Retry time.Duration
}

const (
	retries   = 6
	maxQueued = 64
)

func NewRanged(ctx context.Context, client *http.Client, url string, size int64, c Chunks) *Ranged {
	if c.Ahead < 1 {
		c.Ahead = 1
	}
	r := &Ranged{
		client: client, url: url, chunk: c.Size, ahead: c.Ahead, window: c.Size * int64(c.Ahead),
		parent: ctx, size: size,
		ask: c.Ask, renew: c.Renew, rate: c.Rate, lead: c.Lead, retry: c.Retry,
		moved: make(chan struct{}, 1),
	}
	r.start(0)
	return r
}

func (r *Ranged) Size() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.size
}

func (r *Ranged) start(from int64) {
	ctx, cancel := context.WithCancel(r.parent)
	chunks := make(chan piece)
	r.cancel, r.chunks, r.cur, r.pos = cancel, chunks, nil, from
	go r.fetch(ctx, chunks, from)
}

type fetched struct {
	data  []byte
	asked int64
	total int64
	err   error
}

func (r *Ranged) SetWindow(bytes int64) {
	r.mu.Lock()
	r.window = max(bytes, r.chunk)
	r.mu.Unlock()
	select {
	case r.moved <- struct{}{}:
	default:
	}
}

func (r *Ranged) fetch(ctx context.Context, out chan<- piece, from int64) {
	defer close(out)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	pending := make(chan chan fetched, maxQueued)
	sized := make(chan struct{})
	go r.launch(ctx, pending, sized, from)
	first := true
	for res := range pending {
		var f fetched
		select {
		case f = <-res:
		case <-ctx.Done():
			return
		}
		if f.total > 0 {
			r.mu.Lock()
			r.size = f.total
			r.mu.Unlock()
		}
		if first {
			close(sized)
			first = false
		}
		select {
		case out <- piece{data: f.data, err: f.err}:
		case <-ctx.Done():
			return
		}
		if f.err != nil || int64(len(f.data)) < f.asked {
			return
		}
	}
}

func (r *Ranged) launch(
	ctx context.Context,
	pending chan<- chan fetched,
	sized <-chan struct{},
	from int64,
) {
	defer close(pending)
	slots := make(chan struct{}, r.ahead)
	for off, size := from, r.chunk; ; off += size {
		if off > from {
			select {
			case <-sized:
			case <-ctx.Done():
				return
			}
		}
		r.mu.Lock()
		whole := r.size
		r.mu.Unlock()
		if whole > 0 && off >= whole {
			return
		}
		if !r.await(ctx, off) {
			return
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		res := make(chan fetched, 1)
		select {
		case pending <- res:
		case <-ctx.Done():
			return
		}
		go func(off, size int64) {
			data, total, err := r.get(ctx, off, size, off > from)
			<-slots
			res <- fetched{data: data, asked: size, total: total, err: err}
		}(off, size)
	}
}

func (r *Ranged) await(ctx context.Context, off int64) bool {
	for {
		r.mu.Lock()
		pos, room := r.pos, r.window
		r.mu.Unlock()
		if r.rate > 0 {
			room = min(room, r.rate*int64(r.lead)/int64(time.Second))
		}
		if off-pos <= room {
			return ctx.Err() == nil
		}
		select {
		case <-r.moved:
		case <-ctx.Done():
			return false
		}
	}
}

func wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (r *Ranged) whole(ctx context.Context, off, size int64) ([]byte, int64, error) {
	data, total, err := r.once(ctx, off, size)
	for n := 0; errors.Is(err, io.ErrUnexpectedEOF) && int64(len(data)) < size && n < retries; n++ {
		slog.Warn(
			"fetch resumes a cut reply",
			"at",
			off,
			"got",
			len(data),
			"of",
			size,
			"attempt",
			n+1,
		)
		var more []byte
		var t int64
		more, t, err = r.once(ctx, off+int64(len(data)), size-int64(len(data)))
		data = append(data, more...)
		total = max(total, t)
	}
	return data, total, err
}

func (r *Ranged) get(ctx context.Context, off, size int64, later bool) ([]byte, int64, error) {
	data, total, err := r.whole(ctx, off, size)
	for n := 0; later && r.rate > 0 && errors.Is(err, errRefused) && n < retries; n++ {
		slog.Warn("fetch retry", "at", off, "attempt", n+1, "in", r.retry)
		if !wait(ctx, r.retry) {
			return nil, 0, ctx.Err()
		}
		data, total, err = r.whole(ctx, off, size)
	}
	if !errors.Is(err, errRefused) || r.renew == nil {
		return data, total, err
	}
	slog.Warn("fetch renew", "at", off)
	fresh, rerr := r.renew(ctx)
	if rerr != nil {
		return nil, 0, fmt.Errorf("%w; renewing: %v", err, rerr)
	}
	r.mu.Lock()
	r.url = fresh
	r.mu.Unlock()
	return r.whole(ctx, off, size)
}

var errRefused = errors.New("fetch: refused")

func (r *Ranged) once(ctx context.Context, off, size int64) ([]byte, int64, error) {
	r.mu.Lock()
	url := r.url
	r.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	to := off + size - 1
	span := fmt.Sprintf("%d-%d", off, to)
	req.Header.Set("Range", "bytes="+span)
	if r.ask != nil {
		r.ask(req)
	}

	began := time.Now()
	resp, err := r.client.Do(req)
	if err != nil {
		slog.Warn("fetch", "range", span, "size", size, "err", err, "took", time.Since(began))
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		slog.Warn(
			"fetch",
			"range",
			span,
			"size",
			size,
			"status",
			resp.Status,
			"took",
			time.Since(began),
			"url",
			url,
			"asked",
			req.Header,
			"answered",
			resp.Header,
			"body",
			string(body),
		)
	}

	switch {
	case resp.StatusCode == http.StatusPartialContent:
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return nil, 0, nil
	case resp.StatusCode == http.StatusOK && off == 0:
		data, err := io.ReadAll(io.LimitReader(resp.Body, size+1))
		slog.Debug(
			"fetch",
			"range",
			span,
			"size",
			size,
			"status",
			resp.Status,
			"got",
			len(data),
			"took",
			time.Since(began),
		)
		if int64(len(data)) > size {
			return nil, 0, fmt.Errorf("fetch: %s ignores ranges", url)
		}
		return data, int64(len(data)), err
	case resp.StatusCode == http.StatusForbidden:
		return nil, 0, fmt.Errorf("%w: range %s: %s", errRefused, span, resp.Status)
	default:
		return nil, 0, fmt.Errorf("fetch: range %s: %s", span, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, size))
	slog.Debug("fetch", "range", span, "size", size, "status", resp.Status, "got", len(data),
		"content-range", resp.Header.Get("Content-Range"), "took", time.Since(began), "err", err)
	return data, total(resp.Header.Get("Content-Range")), err
}

func total(h string) int64 {
	_, after, ok := strings.Cut(h, "/")
	if !ok || after == "*" {
		return 0
	}
	n, _ := strconv.ParseInt(after, 10, 64)
	return n
}

func (r *Ranged) Read(p []byte) (int, error) {
	for {
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return 0, io.ErrClosedPipe
		}
		if len(r.cur) > 0 {
			n := copy(p, r.cur)
			r.cur = r.cur[n:]
			r.pos += int64(n)
			r.mu.Unlock()
			select {
			case r.moved <- struct{}{}:
			default:
			}
			return n, nil
		}
		chunks := r.chunks
		r.mu.Unlock()

		next, ok := <-chunks
		if !ok {
			return 0, io.EOF
		}
		if next.err != nil {
			return 0, next.err
		}
		if len(next.data) == 0 {
			return 0, io.EOF
		}

		r.mu.Lock()
		if r.chunks == chunks {
			r.cur = next.data
		}
		r.mu.Unlock()
	}
}

func (r *Ranged) From(off int64) {
	slog.Debug("fetch from", "at", off)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancel()
	r.start(off)
}

func (r *Ranged) Seek(offset int64, whence int) (int64, error) {
	r.mu.Lock()
	pos, size, near := r.pos, r.size, r.window
	r.mu.Unlock()
	to := offset
	switch whence {
	case io.SeekCurrent:
		to += pos
	case io.SeekEnd:
		if size <= 0 {
			return pos, errors.New("fetch: seeking from the end of a stream of unknown size")
		}
		to += size
	}
	switch {
	case to < 0:
		return pos, fmt.Errorf("fetch: seeking to %d", to)
	case to == pos:
	case to > pos && to-pos <= near:
		if _, err := io.CopyN(io.Discard, r, to-pos); err != nil && !errors.Is(err, io.EOF) {
			return pos, err
		}
	default:
		r.From(to)
	}
	return to, nil
}

func (r *Ranged) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.cancel()
	return nil
}
