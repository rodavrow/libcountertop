package unplugged

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/surface"
	"github.com/ygelfand/libcountertop/pkg/media/cast/protocols/youtube"
	"github.com/ygelfand/libcountertop/pkg/media/cenc"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/sealed"
	media "github.com/ygelfand/libcountertop/pkg/media/youtube"
)

var (
	unpluggedPlayer = "https://youtubei.googleapis.com/youtubei/v1/player?key=AIzaSyBoV7Fjr-XX5PO6SchLPINEMLkSkXVOh5M&prettyPrint=false"
	licenseURL      = "https://tv.youtube.com/youtubei/v1/player/get_drm_license?alt=json"
	guideURL        = "https://tv.youtube.com/youtubei/v1/next?prettyPrint=false"
	heartbeatURL    = "https://tv.youtube.com/youtubei/v1/player/heartbeat?alt=json"
)

const (
	unpluggedClient  = "IOS_UNPLUGGED"
	unpluggedVersion = "10.39.0"
	unpluggedAgent   = "com.google.ios.youtubeunplugged/10.39.0 (iPhone16,2; U; CPU iOS 18_6 like Mac OS X)"

	licenseOrigin  = "https://tv.youtube.com"
	licenseClient  = "WEB_UNPLUGGED"
	licenseVersion = "1.20260928.04.00"
	licenseNumber  = "41"

	segmentWait  = time.Second
	heldSeconds  = 30
	tvStartWait  = 20 * time.Second
	segmentLimit = 32 << 20
)

type unpluggedFormat struct {
	Itag       int    `json:"itag"`
	URL        string `json:"url"`
	MimeType   string `json:"mimeType"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	FPS        int    `json:"fps"`
	Bitrate    int    `json:"bitrate"`
	AudioTrack *struct {
		AudioIsDefault bool `json:"audioIsDefault"`
	} `json:"audioTrack"`
	InitRange  *byteRange `json:"initRange"`
	IndexRange *byteRange `json:"indexRange"`
}

type byteRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type unpluggedAnswer struct {
	PlayabilityStatus struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"playabilityStatus"`
	StreamingData struct {
		AdaptiveFormats []unpluggedFormat `json:"adaptiveFormats"`
		DRMParams       string            `json:"drmParams"`
	} `json:"streamingData"`
	HeartbeatParams struct {
		DRMSessionID string `json:"drmSessionId"`
		Token        string `json:"heartbeatToken"`
		ServerData   string `json:"heartbeatServerData"`
		Interval     string `json:"intervalMilliseconds"`
	} `json:"heartbeatParams"`
	VideoDetails struct {
		Title         string `json:"title"`
		Author        string `json:"author"`
		IsLive        bool   `json:"isLive"`
		LengthSeconds string `json:"lengthSeconds"`
		Thumbnail     struct {
			Thumbnails []struct {
				URL string `json:"url"`
			} `json:"thumbnails"`
		} `json:"thumbnail"`
	} `json:"videoDetails"`
	PlayerConfig struct {
		Live struct {
			MinDvrSequence string `json:"minDvrSequence"`
		} `json:"manifestlessWindowedLiveConfig"`
	} `json:"playerConfig"`
}

func credential(ctt string) map[string]any {
	return map[string]any{
		"credentialTransferTokens": []map[string]string{{"token": ctt, "scope": "VIDEO"}},
	}
}

func postJSON(
	ctx context.Context,
	hc *http.Client,
	target string,
	body any,
	headers map[string]string,
	out any,
) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", resp.Status, bytes.TrimSpace(data[:min(len(data), 2048)]))
	}
	return json.Unmarshal(data, out)
}

func unpluggedPlay(
	ctx context.Context,
	hc *http.Client,
	ctt, id, params string,
) (*unpluggedAnswer, error) {
	body := map[string]any{
		"videoId": id,
		"params":  params,
		"context": map[string]any{
			"client": map[string]string{
				"hl":            "en",
				"gl":            "US",
				"clientName":    unpluggedClient,
				"clientVersion": unpluggedVersion,
			},
			"user":    credential(ctt),
			"request": map[string]bool{"useSsl": true},
		},
		"playbackContext": map[string]any{
			"contentPlaybackContext": map[string]string{"html5Preference": "HTML5_PREF_WANTS"},
		},
		"racyCheckOk": true,
	}
	var a unpluggedAnswer
	err := postJSON(
		ctx,
		hc,
		unpluggedPlayer,
		body,
		map[string]string{
			"User-Agent":               unpluggedAgent,
			"X-Youtube-Client-Version": unpluggedVersion,
		},
		&a,
	)
	if err != nil {
		return nil, fmt.Errorf("youtube tv: player: %w", err)
	}
	if a.PlayabilityStatus.Status != "OK" {
		return nil, fmt.Errorf(
			"youtube tv: %s: %s",
			a.PlayabilityStatus.Status,
			a.PlayabilityStatus.Reason,
		)
	}
	return &a, nil
}

func pickUnplugged(fs []unpluggedFormat, limits playback.Target) (video, audio *unpluggedFormat) {
	for i := range fs {
		f := &fs[i]
		switch {
		case strings.HasPrefix(f.MimeType, "video/mp4") && strings.Contains(f.MimeType, "avc1") && within(f.Height, limits.Tallest) && within(f.FPS, limits.Fastest):
			if video == nil || f.Height > video.Height ||
				f.Height == video.Height && f.Bitrate > video.Bitrate {
				video = f
			}
		case strings.HasPrefix(f.MimeType, "audio/mp4") && strings.Contains(f.MimeType, "mp4a.40.2"):
			def := f.AudioTrack == nil || f.AudioTrack.AudioIsDefault
			if def && (audio == nil || f.Bitrate > audio.Bitrate) {
				audio = f
			}
		}
	}
	return video, audio
}

func nonce() string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	b := make([]byte, 16)
	rand.Read(b)
	for i := range b {
		b[i] = alphabet[b[i]&63]
	}
	return string(b)
}

func unpluggedLicense(
	ctx context.Context,
	hc *http.Client,
	ctt, id, cpn, session, params string,
	live bool,
	challenge []byte,
) ([]byte, error) {
	pdrm, _ := url.QueryUnescape(params)
	body := map[string]any{
		"context": map[string]any{
			"client": map[string]string{
				"hl":            "en",
				"gl":            "US",
				"clientName":    licenseClient,
				"clientVersion": licenseVersion,
			},
			"user": credential(ctt),
		},
		"drmSystem":       "DRM_SYSTEM_WIDEVINE",
		"videoId":         id,
		"cpn":             cpn,
		"sessionId":       session,
		"licenseRequest":  base64.StdEncoding.EncodeToString(challenge),
		"drmParams":       pdrm,
		"drmVideoFeature": "DRM_VIDEO_FEATURE_SDR",
	}
	if live {
		body["isKeyRotated"] = true
		body["cryptoPeriodIndex"] = time.Now().Unix() / 86400
	}
	var a struct {
		Status  string `json:"status"`
		License string `json:"license"`
	}
	err := postJSON(ctx, hc, licenseURL, body, map[string]string{
		"Origin": licenseOrigin, "X-Origin": licenseOrigin,
		"X-Youtube-Client-Name": licenseNumber, "X-Youtube-Client-Version": licenseVersion,
	}, &a)
	if err != nil {
		return nil, fmt.Errorf("youtube tv: license: %w", err)
	}
	if a.Status != "LICENSE_STATUS_OK" || a.License == "" {
		return nil, fmt.Errorf("youtube tv: license %s", a.Status)
	}
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(a.License, "="))
}

const (
	airingRetry = 5 * time.Minute
	airingSlack = 5 * time.Second
)

type textRuns struct {
	Runs []struct {
		Text string `json:"text"`
	} `json:"runs"`
	SimpleText string `json:"simpleText"`
}

func (t textRuns) String() string {
	if t.SimpleText != "" {
		return t.SimpleText
	}
	var b strings.Builder
	for _, r := range t.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

type thumbs struct {
	Thumbnails []struct {
		URL string `json:"url"`
	} `json:"thumbnails"`
}

func (t thumbs) last() string {
	if len(t.Thumbnails) == 0 {
		return ""
	}
	u := t.Thumbnails[len(t.Thumbnails)-1].URL
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	return u
}

type airing struct {
	title, network, rating, slot, art, mark string
	ends                                    time.Time
	ctt                                     string
}

func unpluggedNext(ctx context.Context, hc *http.Client, ctt, id string) (airing, error) {
	body := map[string]any{
		"videoId": id,
		"context": map[string]any{
			"client": map[string]string{
				"hl":            "en",
				"gl":            "US",
				"clientName":    licenseClient,
				"clientVersion": licenseVersion,
			},
			"user": credential(ctt),
		},
	}
	var a struct {
		Contents struct {
			Single struct {
				Results struct {
					Tabbed struct {
						Metadata struct {
							Renderer struct {
								PrimaryText   textRuns `json:"primaryText"`
								SecondaryText textRuns `json:"secondaryText"`
								TertiaryText  textRuns `json:"tertiaryText"`
								NetworkName   textRuns `json:"networkName"`
								EndTime       string   `json:"endTimeSeconds"`
								Thumbnail     thumbs   `json:"thumbnail"`
								NetworkIcon   thumbs   `json:"networkIcon"`
							} `json:"unpluggedVideoMetadataRenderer"`
						} `json:"videoMetadata"`
					} `json:"watchNextTabbedResultsRenderer"`
				} `json:"results"`
			} `json:"singleColumnWatchNextResults"`
		} `json:"contents"`
		Current struct {
			Watch struct {
				Config struct {
					Token struct {
						Transfer []struct {
							Token string `json:"token"`
						} `json:"credentialTransferTokens"`
					} `json:"videoAuthorizationToken"`
				} `json:"watchEndpointSupportedAuthorizationTokenConfig"`
			} `json:"watchEndpoint"`
		} `json:"currentVideoEndpoint"`
	}
	err := postJSON(
		ctx,
		hc,
		guideURL,
		body,
		map[string]string{"Origin": licenseOrigin, "X-Origin": licenseOrigin},
		&a,
	)
	if err != nil {
		return airing{}, fmt.Errorf("youtube tv: next: %w", err)
	}
	m := a.Contents.Single.Results.Tabbed.Metadata.Renderer
	out := airing{
		title:   m.PrimaryText.String(),
		network: m.NetworkName.String(),
		rating:  m.SecondaryText.String(),
		slot:    strings.TrimSpace(strings.TrimPrefix(m.TertiaryText.String(), "Live •")),
	}
	out.art, out.mark = m.Thumbnail.last(), m.NetworkIcon.last()
	if s, err := strconv.ParseInt(m.EndTime, 10, 64); err == nil && s > 0 {
		out.ends = time.Unix(s, 0)
	}
	if t := a.Current.Watch.Config.Token.Transfer; len(t) > 0 {
		out.ctt = t[0].Token
	}
	if out.title == "" {
		return out, errors.New("youtube tv: next carried no airing")
	}
	return out, nil
}

func (u *unplugged) guide(ctx context.Context) {
	for ctx.Err() == nil {
		u.licMu.Lock()
		ctt := u.ctt
		u.licMu.Unlock()
		a, err := unpluggedNext(ctx, u.hc, ctt, u.id)
		next := airingRetry
		if err != nil {
			slog.Warn("youtube tv guide", "video", u.id, "err", err)
		} else {
			if a.ctt != "" {
				u.licMu.Lock()
				u.ctt = a.ctt
				u.licMu.Unlock()
			}
			u.mu.Lock()
			u.info.Title = a.title
			if a.network != "" {
				u.info.Author = a.network
			}
			u.album = strings.Join(nonEmpty(a.rating, a.slot), " · ")
			if a.art != "" {
				u.info.Thumbnail = a.art
			}
			if a.mark != "" {
				u.mark = a.mark
			}
			changed := u.changed
			u.mu.Unlock()
			slog.Info(
				"youtube tv airing",
				"video",
				u.id,
				"title",
				a.title,
				"network",
				a.network,
				"slot",
				a.slot,
				"ends",
				a.ends,
			)
			if changed != nil {
				changed()
			}
			if !a.ends.IsZero() {
				next = max(time.Until(a.ends)+airingSlack, airingSlack)
			}
		}
		wait(ctx, next)
	}
}

const heartbeatEvery = 30 * time.Second

var heartbeatChecks = []string{
	"HEARTBEAT_CHECK_TYPE_LIVE_STREAM_STATUS",
	"HEARTBEAT_CHECK_TYPE_YPC",
	"HEARTBEAT_CHECK_TYPE_UNPLUGGED",
}

func (u *unplugged) heartbeat(ctx context.Context, token, data, interval string) {
	every := heartbeatEvery
	if ms, err := strconv.Atoi(interval); err == nil && ms > 0 {
		every = time.Duration(ms) * time.Millisecond
	}
	for seq := 0; ctx.Err() == nil; seq++ {
		wait(ctx, every)
		if ctx.Err() != nil {
			return
		}
		u.licMu.Lock()
		ctt := u.ctt
		u.licMu.Unlock()
		at := strconv.FormatInt(time.Now().Add(-media.LiveLead).UnixMilli(), 10)
		body := map[string]any{
			"videoId":             u.id,
			"sequenceNumber":      seq,
			"heartbeatServerData": data,
			"heartbeatToken":      token,
			"cpn":                 u.cpn,
			"heartbeatRequestParams": map[string]any{
				"heartbeatChecks": heartbeatChecks,
				"unpluggedParams": map[string]string{"clientPlayerPositionUtcMillis": at},
			},
			"playbackState": map[string]any{
				"playbackPosition": map[string]string{"utcTimeMillis": at},
			},
			"context": map[string]any{
				"client": map[string]string{
					"hl":            "en",
					"gl":            "US",
					"clientName":    licenseClient,
					"clientVersion": licenseVersion,
				},
				"user": credential(ctt),
			},
		}
		var a struct {
			Playability struct {
				Status string `json:"status"`
				Reason string `json:"reason"`
			} `json:"playabilityStatus"`
			Poll       string `json:"pollDelayMs"`
			ServerData string `json:"heartbeatServerData"`
		}
		err := postJSON(ctx, u.hc, heartbeatURL, body, map[string]string{
			"Origin": licenseOrigin, "X-Origin": licenseOrigin,
			"X-Youtube-Client-Name": licenseNumber, "X-Youtube-Client-Version": licenseVersion,
		}, &a)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("youtube tv heartbeat", "video", u.id, "seq", seq, "err", err)
			}
			continue
		}
		if a.Playability.Status != "OK" {
			slog.Warn(
				"youtube tv heartbeat refused",
				"video",
				u.id,
				"status",
				a.Playability.Status,
				"reason",
				a.Playability.Reason,
			)
			u.fail(
				fmt.Errorf(
					"youtube tv: %s",
					strings.ToLower(
						strings.Join(nonEmpty(a.Playability.Status, a.Playability.Reason), ": "),
					),
				),
			)
			return
		}
		if a.ServerData != "" {
			data = a.ServerData
		}
		if ms, err := strconv.Atoi(a.Poll); err == nil && ms > 0 {
			every = time.Duration(ms) * time.Millisecond
		}
		if seq == 0 {
			slog.Debug("youtube tv heartbeat", "video", u.id, "every", every)
		}
	}
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (u *unplugged) Info() media.Info {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.info
}

func (u *unplugged) Showing() playback.Showing {
	u.mu.Lock()
	defer u.mu.Unlock()
	return playback.Showing{
		Title:  u.info.Title,
		Artist: u.info.Author,
		Album:  u.album,
		Art:    u.info.Thumbnail,
		Mark:   u.mark,
		Length: u.info.Duration,
	}
}

func (u *unplugged) Start() time.Duration {
	if !u.recorded {
		return 0
	}
	origin, _ := u.p.Origin()
	return origin
}

func (u *unplugged) Elapsed() time.Duration {
	start := u.Start()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.began.IsZero() {
		return start
	}
	return start + time.Since(u.began)
}

func (u *unplugged) Window() (oldest, edge time.Time, ok bool) {
	return time.Time{}, time.Time{}, false
}

func (u *unplugged) Base() time.Time { return time.Time{} }

func (u *unplugged) Marks() []playback.Mark { return nil }

func (u *unplugged) Fast() {}

func (u *unplugged) Seek(time.Duration) {}

func (u *unplugged) Pictured() bool { return true }

func (u *unplugged) Pictures(context.Context) (io.ReadCloser, time.Duration, error) {
	return nil, 0, nil
}

func (u *unplugged) Live(context.Context) (playback.Picture, error) {
	pic := u.Picture()
	base := u.Start()
	if base == 0 {
		return pic, nil
	}
	next := pic.Sealed
	pic.Sealed = func(ctx context.Context) ([]byte, time.Duration, *cenc.Crypt, error) {
		data, at, crypt, err := next(ctx)
		return data, at + base, crypt, err
	}
	return pic, nil
}

type unplugged struct {
	hc      *http.Client
	p       *sealed.Player
	ctt, id string
	cpn     string
	session string
	params  string

	Width, Height int
	info          media.Info
	album         string
	mark          string
	changed       func()
	began         time.Time
	recorded      bool

	cancel context.CancelFunc

	mu    sync.Mutex
	licMu sync.Mutex
}

func TV(helper func() *surface.Client) youtube.TV {
	return func(ctx context.Context, r youtube.TVRequest) (youtube.Media, error) {
		return open(ctx, helper(), r)
	}
}

func open(ctx context.Context, surf *surface.Client, r youtube.TVRequest) (*unplugged, error) {
	id, params, ctt, at := r.ID, r.Params, r.CTT, r.At
	if ctt == "" {
		return nil, errors.New("youtube tv: the phone sent no credential")
	}
	a, err := unpluggedPlay(ctx, r.HTTP, ctt, id, params)
	if err != nil {
		return nil, err
	}
	video, audio := pickUnplugged(a.StreamingData.AdaptiveFormats, r.Limits)
	if video == nil || audio == nil {
		return nil, errors.New("youtube tv: no H.264 and AAC formats offered")
	}
	u := &unplugged{
		hc: r.HTTP, ctt: ctt, id: id, cpn: nonce(),
		session: a.HeartbeatParams.DRMSessionID, params: a.StreamingData.DRMParams,
		Width: video.Width, Height: video.Height, changed: r.Changed,
	}
	u.p, err = sealed.OpenWithoutPrivacy("youtube tv", surf, u.licensed, r.Resample)
	if err != nil {
		return nil, err
	}
	run, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	u.info = media.Info{
		ID:     id,
		Title:  a.VideoDetails.Title,
		Author: a.VideoDetails.Author,
		Codec:  "aac",
	}
	if th := a.VideoDetails.Thumbnail.Thumbnails; len(th) > 0 {
		u.info.Thumbnail = th[len(th)-1].URL
		if strings.HasPrefix(u.info.Thumbnail, "//") {
			u.info.Thumbnail = "https:" + u.info.Thumbnail
		}
	}
	slog.Debug(
		"youtube tv formats",
		"video",
		id,
		"picture",
		fmt.Sprintf("%dx%d@%d itag %d", video.Width, video.Height, video.FPS, video.Itag),
		"audio itag",
		audio.Itag,
	)

	if recorded(a, video, audio) {
		u.recorded = true
		if err := u.recording(run, a, video, audio, at); err != nil {
			u.shut()
			return nil, err
		}
	} else {
		head, err := u.head(run, audio.URL, a.PlayerConfig.Live.MinDvrSequence)
		if err != nil {
			u.shut()
			return nil, err
		}
		oldest, _ := strconv.ParseInt(a.PlayerConfig.Live.MinDvrSequence, 10, 64)
		start := tvStart(head, oldest, media.LiveLead, at, time.Now())
		go func() { u.fail(u.follow(run, video.URL, start, true)) }()
		go func() { u.fail(u.follow(run, audio.URL, start, false)) }()
		go u.guide(run)
	}
	go u.heartbeat(
		run,
		a.HeartbeatParams.Token,
		a.HeartbeatParams.ServerData,
		a.HeartbeatParams.Interval,
	)

	wait := time.NewTimer(tvStartWait)
	defer wait.Stop()
	select {
	case <-u.p.Ready():
		return u, nil
	case <-u.p.Done():
		err := u.p.Failure()
		u.shut()
		return nil, err
	case <-ctx.Done():
		u.shut()
		return nil, ctx.Err()
	case <-wait.C:
		u.shut()
		return nil, errors.New("youtube tv: no picture arrived")
	}
}

func (u *unplugged) head(ctx context.Context, base, from string) (int64, error) {
	sq, _ := strconv.ParseInt(from, 10, 64)
	_, hdr, err := u.segment(ctx, base, sq)
	if err != nil {
		return 0, err
	}
	head, err := strconv.ParseInt(hdr.Get("X-Head-Seqnum"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("youtube tv: no live edge in %q", hdr.Get("X-Head-Seqnum"))
	}
	return head, nil
}

func (u *unplugged) segment(
	ctx context.Context,
	base string,
	sq int64,
) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		base+"&sq="+strconv.FormatInt(sq, 10),
		nil,
	)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", unpluggedAgent)
	resp, err := u.hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, resp.Header, &statusError{code: resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, segmentLimit))
	return b, resp.Header, err
}

type statusError struct{ code int }

func (e *statusError) Error() string { return "youtube tv: segment " + strconv.Itoa(e.code) }

func (u *unplugged) follow(ctx context.Context, base string, sq int64, video bool) error {
	var track *cenc.Track
	misses := 0
	for ctx.Err() == nil {
		b, hdr, err := u.segment(ctx, base, sq)
		if err != nil {
			var se *statusError
			if errors.As(err, &se) && misses < 30 {
				if head, _ := strconv.ParseInt(
					hdr.Get("X-Head-Seqnum"),
					10,
					64,
				); head > 0 &&
					sq > head {
					misses++
					wait(ctx, segmentWait)
					continue
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			misses++
			if misses > 30 {
				return fmt.Errorf("youtube tv: sq %d: %w", sq, err)
			}
			wait(ctx, segmentWait)
			continue
		}
		misses = 0
		t, err := cenc.ParseInit(b)
		if err != nil {
			return fmt.Errorf("youtube tv: sq %d: %w", sq, err)
		}
		first := track == nil
		if first {
			track = &t
		}
		samples, pssh, err := cenc.ParseFragment(*track, b)
		if err != nil {
			return fmt.Errorf("youtube tv: sq %d: %w", sq, err)
		}
		if err := u.p.License(ctx, append(track.PSSH, pssh...)); err != nil {
			return err
		}
		if first && !video {
			if err := u.p.OpenAudio(t); err != nil {
				return err
			}
		}
		for _, s := range samples {
			if video {
				if err := u.p.Picture(ctx, *track, s); err != nil {
					return err
				}
			} else if err := u.p.Sound(*track, s); err != nil {
				return err
			}
		}
		sq++
	}
	return ctx.Err()
}

func (u *unplugged) licensed(ctx context.Context, challenge []byte) ([]byte, error) {
	u.licMu.Lock()
	ctt := u.ctt
	u.licMu.Unlock()
	return unpluggedLicense(
		ctx,
		u.hc,
		ctt,
		u.id,
		u.cpn,
		u.session,
		u.params,
		!u.recorded,
		challenge,
	)
}

func (u *unplugged) Read(ctx context.Context, out []int16) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	u.mu.Lock()
	if u.began.IsZero() {
		u.began = time.Now()
	}
	u.mu.Unlock()
	return u.p.Read(out)
}

func (u *unplugged) Picture() playback.Picture {
	return u.p.Video(playback.H264, u.Width, u.Height)
}

func (u *unplugged) fail(err error) {
	u.p.Fail(err)
	u.cancel()
}

func (u *unplugged) shut() {
	u.cancel()
	u.p.Close()
}

func (u *unplugged) Close() { u.shut() }

const tvSegment = 5 * time.Second

func tvStart(head, oldest int64, delay, at time.Duration, now time.Time) int64 {
	lead := max(int64(delay/tvSegment), 1)
	start := head - lead
	if media.WallClock(at) {
		if back := int64(now.Sub(time.Unix(0, 0).Add(at)) / tvSegment); back > lead {
			start = max(head-back, oldest)
		}
	}
	return start
}

func within(v, most int) bool { return most <= 0 || v <= most }

func wait(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
