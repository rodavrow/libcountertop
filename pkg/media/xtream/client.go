package xtream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const answerMost = 64 << 20

var (
	ErrSignIn  = errors.New("xtream: the server refused the username or password")
	ErrExpired = errors.New("xtream: the account is not active")
)

type Client struct {
	base     string
	username string
	password string
	http     *http.Client
}

func NewClient(server, username, password string, h *http.Client) (*Client, error) {
	base, err := normalize(server)
	if err != nil {
		return nil, err
	}
	if username == "" || password == "" {
		return nil, errors.New("xtream: a username and password are needed")
	}
	return &Client{base: base, username: username, password: password, http: h}, nil
}

func normalize(server string) (string, error) {
	s := strings.TrimSpace(server)
	if s == "" {
		return "", errors.New("xtream: no server")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("xtream: server %q is not an address", server)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("xtream: server %q is not http or https", server)
	}
	u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/player_api.php"), "/")
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

func (c *Client) ask(ctx context.Context, action string, extra url.Values, into any) error {
	q := url.Values{"username": {c.username}, "password": {c.password}}
	if action != "" {
		q.Set("action", action)
	}
	maps.Copy(q, extra)
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.base+"/player_api.php?"+q.Encode(),
		nil,
	)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("xtream: %s: %w", described(action), redact(err, c.password))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrSignIn
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("xtream: %s: %s", described(action), resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, answerMost))
	if err != nil {
		return fmt.Errorf("xtream: %s: %w", described(action), err)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("xtream: %s: %w", described(action), err)
	}
	return nil
}

func described(action string) string {
	if action == "" {
		return "signing in"
	}
	return action
}

func redact(err error, secret string) error {
	if secret == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), url.QueryEscape(secret), "…"))
}

func (c *Client) SignIn(ctx context.Context) (Account, error) {
	var a account
	if err := c.ask(ctx, "", nil, &a); err != nil {
		return Account{}, err
	}
	if !bool(a.User.Auth) {
		return Account{}, ErrSignIn
	}
	if a.User.Status != "" && !strings.EqualFold(a.User.Status, "active") {
		return Account{}, fmt.Errorf("%w: %s", ErrExpired, a.User.Status)
	}
	return Account{
		Username:       a.User.Username,
		Status:         a.User.Status,
		Expires:        a.User.Expires.Time,
		MaxConnections: int(a.User.MaxConnections),
		Active:         int(a.User.Active),
		Formats:        a.User.Formats,
		Server:         a.Server.URL,
	}, nil
}

func (c *Client) LiveCategories(ctx context.Context) ([]Category, error) {
	return c.categories(ctx, "get_live_categories")
}

func (c *Client) LiveChannels(ctx context.Context, category string) ([]Channel, error) {
	var got []channel
	if err := c.ask(ctx, "get_live_streams", inCategory(category), &got); err != nil {
		return nil, err
	}
	out := make([]Channel, 0, len(got))
	for _, g := range got {
		if g.ID == 0 {
			continue
		}
		out = append(out, Channel{
			ID:       int64(g.ID),
			Number:   int(g.Number),
			Name:     strings.TrimSpace(g.Name),
			Logo:     g.Logo,
			Category: id(g.Category),
			Guide:    g.Guide,
			Archive:  bool(g.Archive),
		})
	}
	return out, nil
}

func (c *Client) Guide(ctx context.Context, channel int64, most int) ([]Programme, error) {
	extra := url.Values{"stream_id": {strconv.FormatInt(channel, 10)}}
	if most > 0 {
		extra.Set("limit", strconv.Itoa(most))
	}
	var got struct {
		Listings []listing `json:"epg_listings"`
	}
	if err := c.ask(ctx, "get_short_epg", extra, &got); err != nil {
		return nil, err
	}
	out := make([]Programme, 0, len(got.Listings))
	for _, l := range got.Listings {
		if l.Start.IsZero() || !l.End.After(l.Start.Time) {
			continue
		}
		out = append(out, Programme{
			Title:       string(l.Title),
			Description: string(l.Description),
			Start:       l.Start.Time,
			End:         l.End.Time,
		})
	}
	return out, nil
}

func (c *Client) LiveURL(channel int64) string {
	return fmt.Sprintf("%s/live/%s/%s/%d.m3u8",
		c.base, url.PathEscape(c.username), url.PathEscape(c.password), channel)
}

func id(b json.RawMessage) string {
	s := raw(b)
	if s == "null" {
		return ""
	}
	return s
}
