package a2dp

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"sync"

	xdraw "golang.org/x/image/draw"

	"github.com/ygelfand/libcountertop/pkg/bluetooth/obex"
	"github.com/ygelfand/libcountertop/pkg/media/picture"
)

const handleDigits = 10_000_000

type thumb struct {
	id     uint64
	handle string
	raw    []byte
	jpeg   []byte
	making bool
	failed bool
}

type artwork struct {
	mu       sync.Mutex
	byID     map[uint64]*thumb
	byHandle map[string]*thumb
	count    int
	made     func()
}

func (a *artwork) of(id uint64, raw []byte) string {
	if id == 0 || len(raw) == 0 {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.byID[id]; t != nil {
		return t.handle
	}
	if a.byID == nil {
		a.byID, a.byHandle = map[uint64]*thumb{}, map[string]*thumb{}
	}
	a.count = (a.count + 1) % handleDigits
	t := &thumb{id: id, handle: fmt.Sprintf("%07d", a.count), raw: raw}
	a.byID[id], a.byHandle[t.handle] = t, t
	return t.handle
}

func (a *artwork) keep(ids map[uint64]bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, t := range a.byID {
		if !ids[id] {
			delete(a.byID, id)
			delete(a.byHandle, t.handle)
		}
	}
}

func (a *artwork) image(handle string) ([]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.byHandle[handle]
	if t == nil || t.failed {
		return nil, false
	}
	if t.jpeg != nil {
		return t.jpeg, true
	}
	if !t.making {
		t.making = true
		go a.make(t)
	}
	return nil, true
}

func (a *artwork) make(t *thumb) {
	encoded, err := thumbnail(t.raw)
	if err != nil {
		slog.Warn("bluetooth out cover art", "handle", t.handle, "bytes", len(t.raw), "err", err)
	}
	a.mu.Lock()
	t.jpeg, t.failed, t.making, t.raw = encoded, err != nil, false, nil
	made := a.made
	a.mu.Unlock()
	if made != nil {
		made()
	}
}

func thumbnail(raw []byte) ([]byte, error) {
	side := obex.ThumbnailSide
	img, err := picture.Decode(raw, image.Pt(side, side), picture.Smooth)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	edge := min(b.Dx(), b.Dy())
	if edge == 0 {
		return nil, fmt.Errorf("an empty picture")
	}
	square := image.Rect(0, 0, edge, edge).Add(b.Min).
		Add(image.Pt((b.Dx()-edge)/2, (b.Dy()-edge)/2))
	out := image.NewRGBA(image.Rect(0, 0, side, side))
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, square, xdraw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
