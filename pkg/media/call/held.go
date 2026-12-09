package call

import (
	"context"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const heldFrames = 64

type dueFrame struct {
	frame rtc.Frame
	at    time.Time
}

type heldPicture struct {
	Picture
	lead   func() time.Duration
	frames chan dueFrame
	ctx    context.Context
	stop   context.CancelFunc
	done   sync.WaitGroup
}

func holdPicture(pic Picture, lead func() time.Duration) *heldPicture {
	ctx, stop := context.WithCancel(context.Background())
	h := &heldPicture{
		Picture: pic,
		lead:    lead,
		frames:  make(chan dueFrame, heldFrames),
		ctx:     ctx,
		stop:    stop,
	}
	h.done.Add(1)
	safe.Go("call video hold", h.run)
	return h
}

func (h *heldPicture) Show(f rtc.Frame) {
	select {
	case h.frames <- dueFrame{frame: f, at: time.Now().Add(h.lead())}:
	case <-h.ctx.Done():
	}
}

func (h *heldPicture) run() {
	defer h.done.Done()
	wait := time.NewTimer(0)
	defer wait.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case d := <-h.frames:
			wait.Reset(time.Until(d.at))
			select {
			case <-h.ctx.Done():
				return
			case <-wait.C:
			}
			h.Picture.Show(d.frame)
		}
	}
}

func (h *heldPicture) Close() {
	h.stop()
	h.done.Wait()
	h.Picture.Close()
}
