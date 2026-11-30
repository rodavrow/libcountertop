package schema

type Twitch struct {
	Device  string `json:"device,omitempty"`
	Access  string `json:"access,omitempty"`
	Refresh string `json:"refresh,omitempty"`
	User    string `json:"user,omitempty"`
	Login   string `json:"login,omitempty"`
	Name    string `json:"name,omitempty"`
	Chat    bool   `json:"chat"`
	AdBlock bool   `json:"adblock"`
	Points  bool   `json:"points"`
}

func DefaultTwitch() Twitch { return Twitch{Chat: true, AdBlock: true, Points: true} }

func (t Twitch) SignedIn() bool { return t.Access != "" && t.User != "" }
