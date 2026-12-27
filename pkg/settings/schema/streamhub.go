package schema

import "maps"

type StreamHub struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password"`
	Bouquet  string `json:"bouquet,omitempty"`
	Channel  string `json:"channel,omitempty"`

	// Tracks is the audio track picked for a channel, by the channel's service reference.
	Tracks map[string]string `json:"tracks,omitempty"`
}

func (s StreamHub) Clone() StreamHub {
	s.Tracks = maps.Clone(s.Tracks)
	return s
}

func (s StreamHub) SignedIn() bool { return s.Server != "" && s.Username != "" && s.Password != "" }
