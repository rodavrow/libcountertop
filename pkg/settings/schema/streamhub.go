package schema

type StreamHub struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password"`
	Bouquet  string `json:"bouquet,omitempty"`
	Channel  string `json:"channel,omitempty"`
}

func (s StreamHub) SignedIn() bool { return s.Server != "" && s.Username != "" && s.Password != "" }
