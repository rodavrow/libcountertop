package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bluenviron/gohlslib/v2/pkg/playlist"
)

const (
	HLSType      = "application/vnd.apple.mpegurl"
	playlistMost = 1 << 20
	noSubtitles  = -1
)

type Stream struct {
	URL         string
	ContentType string
	Direct      bool
	Session     string
	Source      string
	Method      string
}

type playbackInfo struct {
	UserID                              string `json:"UserId"`
	MaxStreamingBitrate                 int
	StartTimeTicks                      int64
	SubtitleStreamIndex                 *int `json:",omitempty"`
	DeviceProfile                       deviceProfile
	EnableDirectPlay                    bool
	EnableDirectStream                  bool
	EnableTranscoding                   bool
	AllowVideoStreamCopy                bool
	AllowAudioStreamCopy                bool
	AutoOpenLiveStream                  bool
	AlwaysBurnInSubtitleWhenTranscoding bool
}

type playbackReply struct {
	MediaSources  []source
	PlaySessionID string `json:"PlaySessionId"`
	ErrorCode     string
}

// Stream asks the server how this panel should play it: the file itself when the decoder
// takes it, otherwise an HLS transcode sized for the screen. Both cover the whole title;
// the player seeks to where it resumes.
func (l *Library) Stream(
	ctx context.Context,
	it Item,
	d Decoder,
	subtitle int,
) (Stream, error) {
	if it.Type == "track" {
		c := ""
		if len(it.Media) > 0 {
			c = it.Media[0].Container
		}
		return Stream{
			URL: l.address("/Audio/"+url.PathEscape(it.RatingKey)+"/stream",
				url.Values{"static": {"true"}}),
			ContentType: trackType(c),
			Direct:      true,
			Method:      "DirectPlay",
		}, nil
	}
	ask := playbackInfo{
		UserID: l.User, MaxStreamingBitrate: maxBitrate,
		DeviceProfile: d.profile(), EnableDirectPlay: true, EnableDirectStream: true,
		EnableTranscoding: true, AllowVideoStreamCopy: true, AllowAudioStreamCopy: true,
		AlwaysBurnInSubtitleWhenTranscoding: true,
	}
	if subtitle != noSubtitles {
		ask.SubtitleStreamIndex = &subtitle
		// A chosen subtitle is burnt in, so the file can't be sent as it is.
		ask.EnableDirectPlay, ask.EnableDirectStream = false, false
	} else {
		none := noSubtitles
		ask.SubtitleStreamIndex = &none
	}
	var r playbackReply
	path := "/Items/" + url.PathEscape(it.RatingKey) + "/PlaybackInfo"
	if err := l.call(ctx, http.MethodPost, path, url.Values{"userId": {l.User}}, ask,
		&r); err != nil {
		return Stream{}, err
	}
	if r.ErrorCode != "" {
		return Stream{}, fmt.Errorf("jellyfin: %s: %s", it.Title, r.ErrorCode)
	}
	if len(r.MediaSources) == 0 {
		return Stream{}, fmt.Errorf("jellyfin: %s has nothing to play", it.Title)
	}
	src := r.MediaSources[0]
	slog.Info("jellyfin playback decision", "item", it.RatingKey,
		"container", src.Container, "direct_play", src.SupportsDirectPlay,
		"direct_stream", src.SupportsDirectStream, "transcode", src.TranscodingURL != "")
	s := Stream{Session: r.PlaySessionID, Source: src.ID}
	if src.TranscodingURL == "" && (src.SupportsDirectPlay || src.SupportsDirectStream) {
		kind, ok := videoType(src.Container)
		if !ok {
			return Stream{}, fmt.Errorf("jellyfin: direct play of a %s container", src.Container)
		}
		s.URL = l.address("/Videos/"+url.PathEscape(it.RatingKey)+"/stream", url.Values{
			"static": {"true"}, "mediaSourceId": {src.ID}, "playSessionId": {r.PlaySessionID},
		})
		s.ContentType, s.Direct, s.Method = kind, true, "DirectPlay"
		return s, nil
	}
	if src.TranscodingURL == "" {
		return Stream{}, fmt.Errorf("jellyfin: %s can't be played or transcoded here", it.Title)
	}
	media, err := l.variant(ctx, src.TranscodingURL)
	if err != nil {
		return Stream{}, err
	}
	s.URL, s.ContentType, s.Method = media, HLSType, "Transcode"
	return s, nil
}

// variant follows the transcode's master playlist to its one media playlist, which is what
// the player opens.
func (l *Library) variant(ctx context.Context, transcoding string) (string, error) {
	master, err := url.Parse(l.Base + transcoding)
	if err != nil {
		return "", fmt.Errorf("jellyfin: transcode: %w", err)
	}
	q := master.Query()
	if q.Get("ApiKey") == "" && q.Get("api_key") == "" {
		q.Set("ApiKey", l.Token)
		master.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, master.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", l.ID.header(l.Token))
	res, err := l.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("jellyfin: transcode start: %w", err)
	}
	defer res.Body.Close()
	if err := status(res.StatusCode, "transcode start"); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, playlistMost))
	if err != nil {
		return "", fmt.Errorf("jellyfin: transcode start: %w", err)
	}
	pl, err := playlist.Unmarshal(raw)
	if err != nil {
		return "", fmt.Errorf("jellyfin: transcode start: %w", err)
	}
	switch p := pl.(type) {
	case *playlist.Media:
		return master.String(), nil
	case *playlist.Multivariant:
		if len(p.Variants) == 0 {
			return "", errors.New("jellyfin: transcode start: no variants")
		}
		media, err := master.Parse(p.Variants[0].URI)
		if err != nil {
			return "", fmt.Errorf("jellyfin: transcode start: %w", err)
		}
		if mq := media.Query(); mq.Get("ApiKey") == "" && mq.Get("api_key") == "" {
			mq.Set("ApiKey", l.Token)
			media.RawQuery = mq.Encode()
		}
		return media.String(), nil
	}
	return "", errors.New("jellyfin: transcode start: unknown playlist")
}

type State string

const (
	Playing   State = "playing"
	Paused    State = "paused"
	Stopped   State = "stopped"
	Buffering State = "buffering"
)

type report struct {
	ItemID        string `json:"ItemId"`
	MediaSourceID string `json:"MediaSourceId,omitempty"`
	PlaySessionID string `json:"PlaySessionId,omitempty"`
	PositionTicks int64
	IsPaused      bool
	CanSeek       bool
	PlayMethod    string `json:",omitempty"`
	EventName     string `json:",omitempty"`
}

// Report tells the server where playback is, so other Jellyfin apps resume from here.
func (l *Library) Report(
	ctx context.Context,
	it Item,
	s Stream,
	st State,
	at time.Duration,
	started bool,
) error {
	r := report{
		ItemID: it.RatingKey, MediaSourceID: s.Source, PlaySessionID: s.Session,
		PositionTicks: int64(at / tick), IsPaused: st == Paused, CanSeek: true,
		PlayMethod: s.Method,
	}
	path := "/Sessions/Playing/Progress"
	switch {
	case st == Stopped:
		path = "/Sessions/Playing/Stopped"
	case !started:
		path = "/Sessions/Playing"
	default:
		r.EventName = "TimeUpdate"
		if st == Paused {
			r.EventName = "Pause"
		}
	}
	return l.call(ctx, http.MethodPost, path, nil, r, nil)
}

func subtitleIndex(id string) int {
	if strings.TrimSpace(id) == "" {
		return noSubtitles
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return noSubtitles
	}
	return n
}
