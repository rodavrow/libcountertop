package youtube

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/playback"
)

const DialTVApp = "YouTubeTV"

type TVRequest struct {
	HTTP     *http.Client
	Resample func(from int) func([]int16) []int16
	Limits   playback.Target
	ID       string
	Params   string
	CTT      string
	At       time.Duration
	Changed  func()
}

type TV func(context.Context, TVRequest) (Media, error)

var errNoTV = errors.New("youtube tv: this device does not play YouTube TV")

func openTV(ctx context.Context, st *station, id string, at time.Duration) (*track, error) {
	if st.tv == nil {
		return nil, errNoTV
	}
	st.mu.Lock()
	ctt, params := st.ctt, st.params
	st.mu.Unlock()
	var limits playback.Target
	if st.env.Video != nil {
		limits = st.env.Video()
	}
	t := &track{station: st}
	m, err := st.tv(ctx, TVRequest{
		HTTP:     st.env.HTTP,
		Resample: st.env.Resample,
		Limits:   limits,
		ID:       id,
		Params:   params,
		CTT:      ctt,
		At:       at,
		Changed: func() {
			if st.env.Output != nil {
				st.env.Output.Changed(t)
			}
		},
	})
	if err != nil {
		return nil, err
	}
	t.Media = m
	return t, nil
}
