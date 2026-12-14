package schema

type Update struct {
	Channel     string `json:"channel"`
	LastVersion string `json:"last_version"`
	Source      string `json:"source,omitempty"`
}

const DefaultChannel = "stable"

func DefaultUpdate() Update { return Update{Channel: DefaultChannel} }
