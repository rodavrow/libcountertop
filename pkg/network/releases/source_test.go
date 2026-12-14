package releases

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseSource(t *testing.T) {
	for raw, want := range map[string]Source{
		"o/fork":                                        {Repo: "https://github.com/o/fork"},
		" o/fork.git ":                                  {Repo: "https://github.com/o/fork"},
		"https://github.com/o/fork":                     {Repo: "https://github.com/o/fork"},
		"https://www.github.com/o/fork/":                {Repo: "https://github.com/o/fork"},
		"https://example.com/fork/manifest.json":        {Manifest: "https://example.com/fork/manifest.json"},
		"http://10.0.0.2:8000/manifest.json":            {Manifest: "http://10.0.0.2:8000/manifest.json"},
		"https://github.com/o/r/releases/download/v1/m": {Manifest: "https://github.com/o/r/releases/download/v1/m"},
	} {
		got, err := ParseSource(raw)
		if err != nil || got != want {
			t.Errorf("ParseSource(%q) = %+v, %v; want %+v", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"",
		"fork",
		"data/local/m.json",
		"/data/local/tmp/manifest.json",
		"file:///data/local/tmp/manifest.json",
		"ftp://example.com/m.json",
		"http:///m.json",
	} {
		if _, err := ParseSource(raw); err == nil {
			t.Errorf("ParseSource(%q) was taken", raw)
		}
	}
}

func TestARepositoryGivesItsNewestManifest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/o/r/releases.atom" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry>
			<link href="https://github.com/o/r/releases/tag/0.0.14-dev.1"/></entry></feed>`))
	}))
	t.Cleanup(srv.Close)

	got, err := Source{Repo: srv.URL + "/o/r"}.Address(context.Background())
	if want := Manifest(srv.URL+"/o/r", "0.0.14-dev.1"); err != nil || got != want {
		t.Errorf("address = %q, %v; want %q", got, err, want)
	}
	got, err = Source{Manifest: "https://example.com/m.json"}.Address(context.Background())
	if err != nil || got != "https://example.com/m.json" {
		t.Errorf("a manifest's address = %q, %v", got, err)
	}
}
