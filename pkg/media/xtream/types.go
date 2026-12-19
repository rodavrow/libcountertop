// Package xtream talks to an Xtream Codes IPTV server: sign-in, live channels and their guide, movies, series and stream URLs.
package xtream

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

type number int64

func (n *number) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(bytes.Trim(b, `"`)))
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil {
			return err
		}
		v = int64(f)
	}
	*n = number(v)
	return nil
}

type flag bool

func (f *flag) UnmarshalJSON(b []byte) error {
	switch strings.ToLower(strings.TrimSpace(string(bytes.Trim(b, `"`)))) {
	case "1", "true", "yes":
		*f = true
	default:
		*f = false
	}
	return nil
}

type unix struct{ time.Time }

func (u *unix) UnmarshalJSON(b []byte) error {
	var n number
	if err := n.UnmarshalJSON(b); err != nil {
		return err
	}
	if n > 0 {
		u.Time = time.Unix(int64(n), 0)
	}
	return nil
}

type encoded string

func (e *encoded) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if d, err := base64.StdEncoding.DecodeString(s); err == nil {
		s = string(d)
	}
	*e = encoded(strings.TrimSpace(s))
	return nil
}

type Account struct {
	Username       string
	Status         string
	Expires        time.Time
	MaxConnections int
	Active         int
	Formats        []string
	Server         string
}

type account struct {
	User struct {
		Auth           flag     `json:"auth"`
		Username       string   `json:"username"`
		Status         string   `json:"status"`
		Expires        unix     `json:"exp_date"`
		MaxConnections number   `json:"max_connections"`
		Active         number   `json:"active_cons"`
		Formats        []string `json:"allowed_output_formats"`
		Message        string   `json:"message"`
	} `json:"user_info"`
	Server struct {
		URL      string `json:"url"`
		Port     string `json:"port"`
		Protocol string `json:"server_protocol"`
	} `json:"server_info"`
}

type Category struct {
	ID   string
	Name string
}

type category struct {
	ID   json.RawMessage `json:"category_id"`
	Name string          `json:"category_name"`
}

type Channel struct {
	ID       int64
	Number   int
	Name     string
	Logo     string
	Category string
	Guide    string
	Archive  bool
}

type channel struct {
	ID       number          `json:"stream_id"`
	Number   number          `json:"num"`
	Name     string          `json:"name"`
	Logo     string          `json:"stream_icon"`
	Category json.RawMessage `json:"category_id"`
	Guide    string          `json:"epg_channel_id"`
	Archive  flag            `json:"tv_archive"`
}

type Programme struct {
	Title       string
	Description string
	Start, End  time.Time
}

type listing struct {
	Title       encoded `json:"title"`
	Description encoded `json:"description"`
	Start       unix    `json:"start_timestamp"`
	End         unix    `json:"stop_timestamp"`
}

func raw(b json.RawMessage) string {
	var s string
	if json.Unmarshal(b, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(b))
}
