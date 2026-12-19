package schema

type IPTV struct {
	Server   string `json:"server,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

func (i IPTV) Complete() bool { return i.Server != "" && i.Username != "" && i.Password != "" }
