package timed

import (
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/background"
	"github.com/ygelfand/libcountertop/pkg/audio/volume"
)

const (
	Rate     = 48000
	Channels = 2
	Bits     = 16
)

type Renderer interface{ Render(at uint64, out []int16) }

type Sink interface {
	Attach(Renderer)
	FrameAt(time.Time) uint64
}

type Controls struct {
	Volume volume.Channel
	Media  interface{ Mute(bool) }
}

type Clock interface {
	Local(server int64) time.Time
	Now() int64
	Synced() bool
}

var (
	_ background.Producer = (*Output)(nil)
	_ Renderer            = (*Output)(nil)
)
