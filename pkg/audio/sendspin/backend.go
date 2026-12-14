package sendspin

import (
	"time"

	"github.com/Sendspin/sendspin-go/pkg/protocol"
	ssync "github.com/Sendspin/sendspin-go/pkg/sync"

	"github.com/ygelfand/libcountertop/pkg/audio/background"
	"github.com/ygelfand/libcountertop/pkg/audio/timed"
)

const Rate = timed.Rate
const Channels = timed.Channels
const Bits = timed.Bits
const StateOff = "off"
const StateWaiting = "waiting"
const StateJoined = "joined"
const StatePlaying = "playing"
const stateWaiting = StateWaiting
const stateJoined = StateJoined
const statePlaying = StatePlaying
const Service = "_sendspin._tcp"
const Domain = "local."
const Path = "/sendspin"
const path = Path

type (
	Renderer = timed.Renderer
	Producer = background.Producer
	Sink     = timed.Sink
	Controls = timed.Controls
	Output   = timed.Output
)

func NewOutput(p Sink, controls ...Controls) *Output {
	return timed.NewOutput("sendspin", p, controls...)
}

type serverClock struct{ c *ssync.ClockSync }

func (s serverClock) Local(server int64) time.Time { return s.c.ServerToLocalTime(server) }
func (s serverClock) Now() int64                   { return s.c.ServerMicrosNow() }

func (s serverClock) Synced() bool { return s.c.CheckQuality() != ssync.QualityLost }

type Arbitration interface {
	Took(Producer)
	Gave(Producer)
}
type Identity struct {
	ID, Model, Manufacturer, Version string
	ArtworkSize                      int
}
type Callbacks struct {
	State      func(string)
	Connection func(*Session)
	Began      func()
	Grouped    func(string)
	Metadata   func(*protocol.MetadataState, func() int64)
	Artwork    func(protocol.ArtworkChunk)
	Controller func(protocol.ControllerState)
}

func (c Callbacks) state(s string) {
	if c.State != nil {
		c.State(s)
	}
}
func (c Callbacks) connection(s *Session) {
	if c.Connection != nil {
		c.Connection(s)
	}
}
func (c Callbacks) began() {
	if c.Began != nil {
		c.Began()
	}
}
func (c Callbacks) grouped(s string) {
	if c.Grouped != nil {
		c.Grouped(s)
	}
}
func (c Callbacks) metadata(m *protocol.MetadataState, now func() int64) {
	if c.Metadata != nil {
		c.Metadata(m, now)
	}
}
func (c Callbacks) artwork(a protocol.ArtworkChunk) {
	if c.Artwork != nil {
		c.Artwork(a)
	}
}

func (c Callbacks) controller(s protocol.ControllerState) {
	if c.Controller != nil {
		c.Controller(s)
	}
}
