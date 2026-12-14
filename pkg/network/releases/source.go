package releases

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Source is a GitHub repository whose newest release is followed, or one manifest's address.
type Source struct {
	Repo     string
	Manifest string
}

var slug = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

var errNoSource = errors.New("releases: no source set")

// ParseSource takes owner/name, a github.com repository address, or a manifest's http(s) address.
func ParseSource(raw string) (Source, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Source{}, errNoSource
	}
	if slug.MatchString(raw) {
		return Source{Repo: github(raw)}, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Source{}, fmt.Errorf(
			"releases: %q is not owner/name or an http or https address",
			raw,
		)
	}
	if strings.TrimPrefix(u.Host, "www.") == "github.com" {
		if path := strings.Trim(u.Path, "/"); slug.MatchString(path) {
			return Source{Repo: github(path)}, nil
		}
	}
	return Source{Manifest: raw}, nil
}

func github(path string) string { return "https://github.com/" + strings.TrimSuffix(path, ".git") }

// Address is the manifest to read: the newest release's, prereleases included, or the one given.
func (s Source) Address(ctx context.Context) (string, error) {
	if s.Repo == "" {
		return s.Manifest, nil
	}
	tag, err := Newest(ctx, s.Repo)
	if err != nil {
		return "", err
	}
	return Manifest(s.Repo, tag), nil
}
