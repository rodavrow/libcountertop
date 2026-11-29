package unplugged

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cenc"
	media "github.com/ygelfand/libcountertop/pkg/media/youtube"
)

func recorded(a *unpluggedAnswer, video, audio *unpluggedFormat) bool {
	return !a.VideoDetails.IsLive && indexed(video) && indexed(audio)
}

func indexed(f *unpluggedFormat) bool { return f.InitRange != nil && f.IndexRange != nil }

type indexedTrack struct {
	url       string
	track     cenc.Track
	fragments []cenc.Fragment
}

func (u *unplugged) recording(
	ctx context.Context,
	a *unpluggedAnswer,
	video, audio *unpluggedFormat,
	at time.Duration,
) error {
	if secs, err := strconv.Atoi(a.VideoDetails.LengthSeconds); err == nil {
		u.mu.Lock()
		u.info.Duration = time.Duration(secs) * time.Second
		u.mu.Unlock()
	}
	pic, err := u.index(ctx, video)
	if err != nil {
		return err
	}
	snd, err := u.index(ctx, audio)
	if err != nil {
		return err
	}
	if media.WallClock(at) || at < 0 {
		at = 0
	}
	from := fragmentAt(pic.fragments, at)
	start := pic.fragments[from].At
	go func() { u.fail(u.replay(ctx, pic, from, true)) }()
	go func() { u.fail(u.replay(ctx, snd, fragmentAt(snd.fragments, start), false)) }()
	return nil
}

func (u *unplugged) index(ctx context.Context, f *unpluggedFormat) (indexedTrack, error) {
	initStart, initEnd, err := span(f.InitRange)
	if err != nil {
		return indexedTrack{}, err
	}
	idxStart, idxEnd, err := span(f.IndexRange)
	if err != nil {
		return indexedTrack{}, err
	}
	init, err := u.ranged(ctx, f.URL, initStart, initEnd)
	if err != nil {
		return indexedTrack{}, err
	}
	track, err := cenc.ParseInit(init)
	if err != nil {
		return indexedTrack{}, fmt.Errorf("youtube tv: itag %d init: %w", f.Itag, err)
	}
	sidx, err := u.ranged(ctx, f.URL, idxStart, idxEnd)
	if err != nil {
		return indexedTrack{}, err
	}
	frags, err := cenc.ParseIndex(sidx, idxStart)
	if err != nil {
		return indexedTrack{}, fmt.Errorf("youtube tv: itag %d index: %w", f.Itag, err)
	}
	if len(frags) == 0 {
		return indexedTrack{}, fmt.Errorf("youtube tv: itag %d has no fragments", f.Itag)
	}
	return indexedTrack{url: f.URL, track: track, fragments: frags}, nil
}

func (u *unplugged) replay(ctx context.Context, t indexedTrack, from int, video bool) error {
	if !video {
		if err := u.p.OpenAudio(t.track); err != nil {
			return err
		}
	}
	for _, f := range t.fragments[from:] {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b, err := u.ranged(ctx, t.url, f.Offset, f.Offset+f.Size-1)
		if err != nil {
			return err
		}
		samples, pssh, err := cenc.ParseFragment(t.track, b)
		if err != nil {
			return fmt.Errorf("youtube tv: fragment at %s: %w", f.At, err)
		}
		if err := u.p.License(ctx, append(t.track.PSSH, pssh...)); err != nil {
			return err
		}
		for _, s := range samples {
			if video {
				if err := u.p.Picture(ctx, t.track, s); err != nil {
					return err
				}
			} else if err := u.p.Sound(t.track, s); err != nil {
				return err
			}
		}
	}
	return io.EOF
}

func fragmentAt(frags []cenc.Fragment, at time.Duration) int {
	i := 0
	for j, f := range frags {
		if f.At > at {
			break
		}
		i = j
	}
	return i
}

func span(r *byteRange) (int64, int64, error) {
	start, err1 := strconv.ParseInt(r.Start, 10, 64)
	end, err2 := strconv.ParseInt(r.End, 10, 64)
	if err1 != nil || err2 != nil || end < start {
		return 0, 0, fmt.Errorf("youtube tv: a byte range %s-%s", r.Start, r.End)
	}
	return start, end, nil
}

func (u *unplugged) ranged(ctx context.Context, url string, from, to int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", unpluggedAgent)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	resp, err := u.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, &statusError{code: resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, segmentLimit))
}
