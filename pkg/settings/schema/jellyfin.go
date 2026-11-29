package schema

type Jellyfin struct {
	Server string `json:"server,omitempty"`
	Device string `json:"device,omitempty"`
	Token  string `json:"token,omitempty"`
	User   string `json:"user,omitempty"`
	Name   string `json:"name,omitempty"`
}

func (j Jellyfin) SignedIn() bool { return j.Token != "" && j.User != "" }
