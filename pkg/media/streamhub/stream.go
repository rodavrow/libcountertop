package streamhub

import (
	"context"
	"errors"
	"net/http"
)

const hlsType = "application/vnd.apple.mpegurl"

// Track is one of a channel's audio tracks. Its label is ready to show.
type Track struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Language string `json:"language"`
}

// Session is a channel being streamed. Track is the audio track the server really plays;
// it and Tracks are empty on a server that does not offer a choice.
type Session struct {
	ID, Playlist, Track string
	Tracks              []Track
}

// Start asks for a channel with the audio track of that id, or the server's default when
// the id is empty or the channel no longer has it.
func (c *Client) Start(ctx context.Context, ref, track string) (Session, error) {
	var r struct {
		ID       string  `json:"sessionId"`
		Playlist string  `json:"playlist"`
		Track    string  `json:"audioTrack"`
		Tracks   []Track `json:"audioTracks"`
	}
	in := map[string]string{"sRef": ref}
	if track != "" {
		in["audioTrack"] = track
	}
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
	return Session{ID: r.ID, Playlist: playlist, Track: r.Track, Tracks: r.Tracks}, nil
}

func (c *Client) Stop(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodPost, "/hls/stop", nil, map[string]string{"sessionId": id}, nil)
}
