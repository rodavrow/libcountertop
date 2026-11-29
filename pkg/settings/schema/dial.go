package schema

type Dial struct {
	Enabled     bool `json:"enabled"`
	KeepPlaying bool `json:"keep_playing,omitempty"`

	Device string `json:"device,omitempty"`
	Music  string `json:"music,omitempty"`
	Video  string `json:"video,omitempty"`
	TV     string `json:"tv,omitempty"`
}
