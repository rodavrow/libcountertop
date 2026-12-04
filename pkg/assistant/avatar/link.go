package avatar

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	display "github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// State is how a wake word's LiveTalking session is doing, as Home Assistant sees it.
type State string

const (
	Off        State = "off"
	Connecting State = "connecting"
	Connected  State = "connected"
	Failed     State = "failed"
)

var errLost = errors.New("avatar: the LiveTalking connection was lost")

// peer is the WebRTC side of a session; rtc.Viewer in the device.
type peer interface {
	Offer(ctx context.Context) (string, error)
	Answered(answer string) error
	Deafen(on bool)
	RequestKey()
	Close() error
}

type dialer func(
	show func(rtc.Frame),
	play func([]int16),
	report func(webrtc.PeerConnectionState),
) (peer, error)

// screen is the hardware video layer the avatar is shown on; callvideo.Stream in the device.
type screen interface {
	Show(rtc.Frame)
	Place(display.Rect, int)
	Cover(bool)
	Hide()
	Delay(time.Duration)
	Refused() bool
	NeedsKey() bool
	Stats() call.LayerStats
	Close()
}

// link is one wake word's LiveTalking session and what it shows and plays.
type link struct {
	slot int
	a    *Avatars

	mu      sync.Mutex
	cfg     schema.Avatar
	state   State
	why     error
	session string
	peer    peer
	gen     uint64
	since   time.Time
	retryAt time.Time
	backoff time.Duration
	holds   int
	closeAt time.Time
	speech  *speech

	// The decoder is fed only while someone wants the picture: primed hidden until it has one,
	// then placed on screen.
	scr       screen
	feeding   bool
	visible   bool
	placedAt  time.Time
	needKey   bool
	shownAt   time.Time
	shownBase uint64
	pictured  bool
	stalled   bool
	// next is the avatar taking over from this one, -1 for none; until nextUntil this picture
	// stays up while that one readies its own.
	next      int
	nextUntil time.Time
	// primedAt is when the decoder started being fed for this showing.
	primedAt time.Time
	// delayOn is the stream the reply's lip-sync delay was last set on.
	delayOn screen
	// reopenAt is when a new stream may open after the last was refused; reopenWait doubles with
	// each refusal in a row, until a picture is shown.
	reopenAt   time.Time
	reopenWait time.Duration
	// keyAsked is when a keyframe was last asked for on behalf of a decoder slow to start.
	keyAsked time.Time
	// followed is the last streamed reply this link followed; LiveTalking names it until its
	// last frame has played, so the next reply must not take it for its own.
	followed  string
	published [2]string
}

func (l *link) follows(reply string) {
	l.mu.Lock()
	l.followed = reply
	l.mu.Unlock()
}

func (l *link) lastFollowed() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.followed
}

func (l *link) snapshot() (State, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state, l.session
}

// reconcile moves the session toward what the settings and the holds want, and keeps the video
// honest. It runs on every tick and after every change.
func (l *link) reconcile(now time.Time, cfg schema.Avatar, busy, keep bool) {
	l.mu.Lock()
	wanted := cfg.Ready() &&
		(cfg.Connection.Always() || l.holds > 0 || now.Before(l.closeAt) || keep)
	open := l.state == Connecting || l.state == Connected
	moved := cfg.URL != l.cfg.URL || cfg.ID != l.cfg.ID
	var closing ended
	switch {
	case open && (!wanted || moved):
		closing = l.drop(Off, nil)
	case l.state == Failed && (!wanted || moved):
		l.state, l.why, l.backoff = Off, nil, 0
	case l.state == Connecting && now.Sub(l.since) > l.a.timing.connect:
		closing = l.fail(fmt.Errorf("avatar: no connection after %s", l.a.timing.connect))
	}
	var start func()
	if wanted && (l.state == Off || (l.state == Failed && !now.Before(l.retryAt))) {
		start = l.connect(now, cfg)
	}
	l.hideIf(now, busy, keep)
	l.mu.Unlock()
	l.close(closing)
	l.publish()
	if start != nil {
		l.a.spawn(start)
	}
}

// hideIf takes the video off the screen when nothing placed it lately, another video needs the
// screen, or the picture stalled; a stall holds until the next wake. keep is that the picture is
// held between announcements or waits for the next avatar's.
func (l *link) hideIf(now time.Time, busy, keep bool) {
	if !l.feeding {
		return
	}
	// A kept picture is placed only at the screen's slower redraws; one the screen stopped
	// placing, under an alarm or an app, still goes.
	unplaced := l.a.timing.unplaced
	if keep {
		unplaced = l.a.timing.heldUnplaced
	}
	stale := now.Sub(l.placedAt) > unplaced
	// Only a picture that was up and stopped is a stall; until the first keyframe arrives the
	// normal look simply stays.
	if !l.stalled && l.pictured && now.Sub(l.shownAt) > l.a.timing.stall {
		slog.Warn("avatar video stalled, showing the normal look", "slot", l.slot+1)
		l.stalled = true
	}
	if stale || busy || l.stalled || l.state != Connected {
		l.rest()
	}
}

// rest stops feeding the decoder and takes the picture off the screen. Callers hold mu.
func (l *link) rest() {
	l.feeding, l.visible, l.pictured = false, false, false
	l.next, l.nextUntil = -1, time.Time{}
	if l.scr != nil {
		l.scr.Hide()
	}
}

// retire takes the picture down and closes its decoder, because another avatar is on screen or
// needs the decoder. It reports whether there was a stream to close.
func (l *link) retire() bool {
	l.mu.Lock()
	l.rest()
	scr := l.scr
	l.scr, l.delayOn = nil, nil
	l.mu.Unlock()
	if scr == nil {
		return false
	}
	scr.Close()
	return true
}

// stays counts the picture as just placed, for the moment between its hold ending and its own
// show placing it.
func (l *link) stays(now time.Time) {
	l.mu.Lock()
	l.placedAt = now
	l.mu.Unlock()
}

// handOver keeps the picture up until slot next has its own, or until then at the latest.
func (l *link) handOver(next int, until time.Time) {
	l.mu.Lock()
	if l.visible {
		l.next, l.nextUntil = next, until
	}
	l.mu.Unlock()
}

// successor is the avatar this one's picture is waiting for, if it still is.
func (l *link) successor(now time.Time) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.next, l.visible && l.next >= 0 && now.Before(l.nextUntil)
}

// connect marks the link connecting and returns the work that opens it, to run once mu is
// released. Callers hold mu.
func (l *link) connect(now time.Time, cfg schema.Avatar) func() {
	l.gen++
	gen := l.gen
	l.cfg, l.state, l.why, l.since, l.session = cfg, Connecting, nil, now, ""
	slog.Info("avatar connecting", "slot", l.slot+1, "url", cfg.URL, "avatar", cfg.ID)
	return func() { l.open(gen, cfg) }
}

func (l *link) open(gen uint64, cfg schema.Avatar) {
	p, err := l.a.dial(
		func(f rtc.Frame) { l.frame(gen, f) },
		func(pcm []int16) { l.heard(gen, pcm) },
		func(s webrtc.PeerConnectionState) { l.report(gen, s) },
	)
	if err != nil {
		l.failed(gen, err)
		return
	}
	p.Deafen(true)
	ctx, cancel := context.WithTimeout(context.Background(), l.a.timing.connect)
	defer cancel()
	offer, err := p.Offer(ctx)
	if err == nil {
		var answer, id string
		answer, id, err = l.a.server(cfg).offer(ctx, offer, cfg.ID)
		if err == nil {
			err = p.Answered(answer)
		}
		if err == nil {
			if !l.opened(gen, p, id) {
				_ = p.Close()
			}
			return
		}
	}
	_ = p.Close()
	l.failed(gen, err)
}

// opened keeps the peer unless the link moved on while it was connecting.
func (l *link) opened(gen uint64, p peer, id string) bool {
	l.mu.Lock()
	if gen != l.gen {
		l.mu.Unlock()
		return false
	}
	l.peer, l.session = p, id
	l.mu.Unlock()
	slog.Info("avatar answered", "slot", l.slot+1, "session", id)
	l.publish()
	return true
}

func (l *link) report(gen uint64, s webrtc.PeerConnectionState) {
	switch s {
	case webrtc.PeerConnectionStateConnected:
		l.mu.Lock()
		if gen == l.gen && l.state == Connecting {
			l.state, l.backoff = Connected, 0
			slog.Info("avatar connected", "slot", l.slot+1, "session", l.session)
		}
		l.mu.Unlock()
		l.publish()
	case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateDisconnected,
		webrtc.PeerConnectionStateClosed:
		l.failed(gen, fmt.Errorf("%w: %s", errLost, s))
	}
}

func (l *link) failed(gen uint64, err error) {
	l.mu.Lock()
	if gen != l.gen || l.state == Off || l.state == Failed {
		l.mu.Unlock()
		return
	}
	closing := l.fail(err)
	l.mu.Unlock()
	l.close(closing)
	l.publish()
}

// fail ends the session and schedules a retry with backoff. Callers hold mu.
func (l *link) fail(err error) ended {
	slog.Warn("avatar connection failed", "slot", l.slot+1, "err", err)
	closing := l.drop(Failed, err)
	l.backoff = min(max(2*l.backoff, l.a.timing.retry), l.a.timing.maxRetry)
	l.retryAt = l.a.now().Add(l.backoff)
	return closing
}

// ended is what a dropped session leaves for the caller to close once mu is released.
type ended struct {
	peer peer
	scr  screen
}

// drop forgets the session and returns its peer and stream for the caller to close after
// unlocking, as closing waits for the callbacks that take mu. The stream goes with the session:
// the next one is a new video stream, which a decoder left from the old one does not show.
// Callers hold mu.
func (l *link) drop(to State, why error) ended {
	e := ended{peer: l.peer, scr: l.scr}
	l.gen++
	l.peer, l.session, l.state, l.why = nil, "", to, why
	if l.speech != nil {
		l.speech.stop(false)
	}
	if l.feeding {
		l.rest()
	}
	l.scr, l.delayOn = nil, nil
	return e
}

func (l *link) close(e ended) {
	if e.scr != nil {
		e.scr.Close()
	}
	if e.peer == nil {
		return
	}
	l.a.spawn(func() {
		if err := e.peer.Close(); err != nil {
			slog.Debug("avatar close", "slot", l.slot+1, "err", err)
		}
	})
}

func (l *link) publish() {
	l.mu.Lock()
	now := [2]string{string(l.state), l.session}
	changed := now != l.published
	l.published = now
	l.mu.Unlock()
	if changed && l.a.published != nil {
		l.a.published(l.slot, State(now[0]), now[1])
	}
}

// frame feeds the video layer while the avatar is on screen; otherwise the decoder rests.
func (l *link) frame(gen uint64, f rtc.Frame) {
	l.mu.Lock()
	if gen != l.gen || !l.feeding || l.scr == nil {
		l.mu.Unlock()
		return
	}
	if l.needKey && !f.Key {
		p := l.peer
		l.mu.Unlock()
		if p != nil {
			p.RequestKey()
		}
		return
	}
	l.needKey = false
	scr := l.scr
	l.mu.Unlock()

	scr.Show(f)

	// A decoder refused outright, not one only slow to start, may be one too many for the
	// board, so the other avatar's is closed. Either way this stream, refused for good, is
	// dropped, and a later showing makes a new one and asks for a keyframe.
	if scr.Refused() {
		l.refused(scr, l.a.makeRoom(l))
		return
	}
	if scr.NeedsKey() {
		l.askKey()
	}
	shown := scr.Stats().Shown
	l.mu.Lock()
	if l.scr != scr {
		// Retired, and perhaps readied again, while the frame was shown; the count is not this
		// stream's.
		l.mu.Unlock()
		return
	}
	first := false
	if shown < l.shownBase {
		// The layer reopened, for a new size or a broken decoder, and its count restarted.
		l.shownBase = 0
	}
	if l.feeding && shown > l.shownBase {
		first = !l.pictured
		l.shownAt, l.shownBase, l.pictured = l.a.now(), shown, true
		l.reopenWait = 0
	}
	l.mu.Unlock()
	if first {
		slog.Info("avatar picture up", "slot", l.slot+1)
	}
}

// askKey asks for a keyframe for a decoder that turned its own away while it was being made,
// which takes many seconds on some boards.
func (l *link) askKey() {
	now := l.a.now()
	l.mu.Lock()
	p := l.peer
	if p == nil || now.Sub(l.keyAsked) < l.a.timing.keyEvery {
		l.mu.Unlock()
		return
	}
	l.keyAsked = now
	l.mu.Unlock()
	p.RequestKey()
}

// refused drops scr, whose decoder would not open. With room made the next stream may open at
// once; without, nothing else was in the way, so it waits, longer with each refusal in a row,
// rather than open and break a decoder every frame.
func (l *link) refused(scr screen, madeRoom bool) {
	l.mu.Lock()
	if l.scr == scr {
		l.scr, l.delayOn = nil, nil
		l.feeding, l.visible, l.pictured = false, false, false
		if !madeRoom {
			l.reopenWait = min(max(2*l.reopenWait, l.a.timing.retry), l.a.timing.maxRetry)
			l.reopenAt = l.a.now().Add(l.reopenWait)
			slog.Warn("avatar stream refused, opening a new one later",
				"slot", l.slot+1, "wait", l.reopenWait)
		}
	}
	l.mu.Unlock()
	scr.Close()
}

func (l *link) heard(gen uint64, pcm []int16) {
	l.mu.Lock()
	s := l.speech
	if gen != l.gen {
		s = nil
	}
	l.mu.Unlock()
	if s != nil {
		s.hear(pcm)
	}
}

// prime feeds the decoder, hidden, so the picture is ready before it is shown; it reports whether
// the picture is up, and until it is the caller keeps drawing the normal look.
func (l *link) prime(busy bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.readyLocked(busy) {
		return false
	}
	if l.scr == nil {
		if l.a.now().Before(l.reopenAt) {
			return false
		}
		if l.scr = l.a.screen(l.slot); l.scr == nil {
			return false
		}
	}
	if l.scr.Refused() {
		return false
	}
	now := l.a.now()
	l.placedAt = now
	if !l.feeding {
		l.feeding, l.visible, l.pictured, l.needKey, l.shownAt = true, false, false, true, now
		l.primedAt = now
		l.shownBase = l.scr.Stats().Shown
		l.scr.Hide()
		if p := l.peer; p != nil {
			l.a.spawn(p.RequestKey)
		}
	}
	return l.pictured
}

// pending reports that the picture is primed but not up yet, within grace of priming.
func (l *link) pending(now time.Time, busy bool, grace time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.readyLocked(busy) && l.feeding && !l.pictured && now.Sub(l.primedAt) < grace
}

// showable reports that the picture is up, or primed and due within grace.
func (l *link) showable(now time.Time, busy bool, grace time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.readyLocked(busy) {
		return false
	}
	return l.pictured || l.feeding && now.Sub(l.primedAt) < grace
}

// onScreen reports that the picture is placed on screen.
func (l *link) onScreen() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.visible
}

func (l *link) ready(busy bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.readyLocked(busy)
}

func (l *link) readyLocked(busy bool) bool {
	return !busy && !l.stalled && l.state == Connected && l.cfg.Ready()
}

// place shows the primed picture in box at depth z, covering the box when cover is set and whole
// inside it otherwise; false while there is none yet.
func (l *link) place(box display.Rect, z int, cover, busy bool) bool {
	if !l.prime(busy) {
		return false
	}
	l.mu.Lock()
	if !l.feeding || l.scr == nil {
		l.mu.Unlock()
		return false
	}
	l.visible = true
	l.next, l.nextUntil = -1, time.Time{}
	l.scr.Cover(cover)
	l.scr.Place(box, z)
	l.mu.Unlock()
	// Now that this picture is up, the avatar that was on screen goes.
	l.a.placed(l)
	return true
}

func (l *link) hold() {
	l.mu.Lock()
	l.holds++
	l.closeAt, l.stalled = time.Time{}, false
	l.mu.Unlock()
}

func (l *link) release(linger time.Duration) {
	l.mu.Lock()
	if l.holds > 0 {
		l.holds--
	}
	if l.holds == 0 {
		l.closeAt = l.a.now().Add(linger)
	}
	l.mu.Unlock()
}

func (l *link) shut() {
	l.mu.Lock()
	closing := l.drop(Off, nil)
	l.mu.Unlock()
	l.close(closing)
}
