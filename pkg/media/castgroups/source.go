package castgroups

import (
	"context"
	"encoding/json"
	"hash/maphash"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	artWait = 15 * time.Second
	artMost = 4 << 20

	mediaSender = "sender-castgroups"

	mediaPause     = 1
	mediaQueueNext = 64
	mediaQueuePrev = 128
)

type Media interface {
	Began(nowplaying.Source)
	Ended(nowplaying.Source)
	Release(nowplaying.Source)
	Changed()
}

var _ nowplaying.Source = (*Member)(nil)

var artSeed = maphash.MakeSeed()

type mediaStatus struct {
	Status []struct {
		CurrentTime      *float64 `json:"currentTime"`
		PlayerState      string   `json:"playerState"`
		MediaSessionID   *int64   `json:"mediaSessionId"`
		SupportedCommand *int64   `json:"supportedMediaCommands"`
		Media            *struct {
			Duration float64 `json:"duration"`
			Metadata struct {
				Title     string `json:"title"`
				Artist    string `json:"artist"`
				AlbumName string `json:"albumName"`
				Images    []struct {
					URL string `json:"url"`
				} `json:"images"`
			} `json:"metadata"`
		} `json:"media"`
	} `json:"status"`
}

type showing struct {
	session   int64
	supported int64
	state     string
	title     string
	artist    string
	album     string
	length    time.Duration
	elapsed   time.Duration
	at        time.Time
	artURL    string
	art       []byte
	artID     uint64
}

func (m *Member) heard(raw string) {
	var s mediaStatus
	if err := json.Unmarshal([]byte(raw), &s); err != nil || len(s.Status) == 0 {
		return
	}
	st := s.Status[0]
	m.mu.Lock()
	if st.PlayerState != "" {
		m.shown.state = st.PlayerState
	}
	if st.MediaSessionID != nil {
		m.shown.session = *st.MediaSessionID
	}
	if st.SupportedCommand != nil {
		m.shown.supported = *st.SupportedCommand
	}
	if st.CurrentTime != nil {
		m.shown.elapsed = time.Duration(*st.CurrentTime * float64(time.Second))
		m.shown.at = time.Now()
	}
	var fetchArt string
	if md := st.Media; md != nil {
		m.shown.title = md.Metadata.Title
		m.shown.artist = md.Metadata.Artist
		m.shown.album = md.Metadata.AlbumName
		m.shown.length = time.Duration(md.Duration * float64(time.Second))
		url := ""
		if len(md.Metadata.Images) > 0 {
			url = md.Metadata.Images[0].URL
		}
		if url != m.shown.artURL {
			m.shown.artURL, m.shown.art, m.shown.artID = url, nil, 0
			fetchArt = url
		}
	}
	m.mu.Unlock()
	if fetchArt != "" {
		safe.Go("cast group art", func() { m.fetchArt(fetchArt) })
	}
	m.changed()
}

func (m *Member) fetchArt(url string) {
	ctx, cancel := context.WithTimeout(context.Background(), artWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	resp, err := fetch.Client(artWait).Do(req)
	if err != nil {
		slog.Debug("cast group art", "err", err)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, artMost))
	if err != nil || len(body) == 0 {
		return
	}
	m.mu.Lock()
	if m.shown.artURL == url {
		m.shown.art, m.shown.artID = body, maphash.Bytes(artSeed, body)
	}
	m.mu.Unlock()
	m.changed()
}

func (m *Member) changed() {
	if m.cfg.Media != nil {
		m.cfg.Media.Changed()
	}
}

func (m *Member) Now() nowplaying.Now {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.shown
	n := nowplaying.Now{
		Title:  s.title,
		Artist: s.artist,
		Album:  s.album,
		Art:    s.art,
		ArtID:  s.artID,
		Length: s.length,
	}
	if s.session != 0 {
		n.Can |= nowplaying.CanStop
		if s.supported&mediaPause != 0 {
			n.Can |= nowplaying.CanPause
		}
		if s.supported&mediaQueueNext != 0 {
			n.Can |= nowplaying.CanNext
		}
		if s.supported&mediaQueuePrev != 0 {
			n.Can |= nowplaying.CanPrevious
		}
	}
	switch s.state {
	case "PAUSED":
		n.Paused = m.playing
	case "IDLE":
	default:
		n.Playing = m.playing
	}
	n.Elapsed = s.elapsed
	if n.Playing && !s.at.IsZero() {
		n.Elapsed += time.Since(s.at)
	}
	if s.length > 0 {
		n.Elapsed = min(n.Elapsed, s.length)
	}
	return n
}

func (m *Member) Kind() nowplaying.Kind { return nowplaying.FromCast }

func (m *Member) Label() string { return m.name }

func (m *Member) Play()     { m.command("PLAY", 0) }
func (m *Member) Pause()    { m.command("PAUSE", 0) }
func (m *Member) Next()     { m.command("QUEUE_UPDATE", 1) }
func (m *Member) Previous() { m.command("QUEUE_UPDATE", -1) }

func (m *Member) command(kind string, jump int) {
	m.mu.Lock()
	session := m.shown.session
	m.requests++
	request := m.requests
	m.mu.Unlock()
	if session == 0 {
		return
	}
	req := map[string]any{
		"type":           kind,
		"mediaSessionId": session,
		"requestId":      request,
	}
	if jump != 0 {
		req["jump"] = jump
	}
	body, err := json.Marshal(req)
	if err != nil {
		return
	}
	m.send(MediaMessage{JSON: string(body), Sender: mediaSender}.Marshal())
}

func (m *Member) Stop() {
	m.send(Unlaunch{Group: m.group}.Marshal())
	m.quiet()
}
