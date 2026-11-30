package streamhub

import (
	"context"
	"errors"
	"net/http"
)

const hlsType = "application/vnd.apple.mpegurl"

type Session struct {
	ID, Playlist string
}

func (c *Client) Start(ctx context.Context, ref string) (Session, error) {
	var r struct {
		ID       string `json:"sessionId"`
		Playlist string `json:"playlist"`
	}
	in := map[string]string{"sRef": ref}
	if err := c.call(ctx, http.MethodPost, "/hls/start", nil, in, &r); err != nil {
		return Session{}, err
	}
	if r.ID == "" || r.Playlist == "" {
		return Session{}, errors.New("streamhub: hls/start: empty reply")
	}
	playlist, err := c.url(r.Playlist)
	if err != nil {
		return Session{}, err
	}
	return Session{ID: r.ID, Playlist: playlist}, nil
}

func (c *Client) Stop(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodPost, "/hls/stop", nil, map[string]string{"sessionId": id}, nil)
}
