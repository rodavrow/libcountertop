package webapi

import (
	"slices"
	"testing"
)

func TestEverySectionSitsUnderAHeading(t *testing.T) {
	known := []string{tierGeneral, tierInterface, tierVoice, tierApplications}
	for _, s := range sections {
		if !slices.Contains(known, s.tier) {
			t.Errorf("%s sits under %q", s.label, s.tier)
		}
	}
	if got := tierOf("nowhere.title"); got != tierGeneral {
		t.Errorf("an unplaced section sits under %s, want general", got)
	}
}

func TestConnectedServicesSplitsOffConnectivity(t *testing.T) {
	for domain, want := range map[string]string{
		"bluetooth": "settings.connectivity", "media": "settings.connectivity", "rtsp": "settings.connectivity",
		"cast": "settings.connectivity", "dial": "settings.connectivity", "call": "settings.connectivity",
		"youtube": "settings.features", "tv": "settings.features", "calendar": "settings.features",
		"todo": "settings.features", "mealie": "settings.features", "jellyfin": "settings.features",
		"twitch":      "settings.features",
		"iptv":        "settings.features",
		"appsections": "appsections.title", "apps": "appsections.title",
		"customdashboards": "customdashboards.title",
	} {
		if _, got, ok := placed(domain); !ok || got != want {
			t.Errorf("%s sits in %q, want %q", domain, got, want)
		}
	}
	for label, tier := range map[string]string{
		"settings.connectivity": tierGeneral, "settings.display": tierInterface,
		"appsections.title": tierInterface, "customdashboards.title": tierInterface,
		"home.title": tierInterface, "voice.title": tierVoice, "settings.assistants": tierVoice,
		"settings.features": tierApplications, "settings.system": tierGeneral,
	} {
		if got := tierOf(label); got != tier {
			t.Errorf("%s sits under %s, want %s", label, got, tier)
		}
	}
}

func TestPhotoServicesSitWithTheServicesAndTheRestStays(t *testing.T) {
	for name, want := range map[string]string{
		"immich.server":  "settings.features",
		"immich.enabled": "settings.features",
		"google.enabled": "settings.features",
		"app.every":      "settings.display",
		"app.fit":        "settings.display",
	} {
		if got := fieldSection("photos", name); got != want {
			t.Errorf("photos %s sits in %s, want %s", name, got, want)
		}
	}
	if got := fieldSection("screen", "immich.server"); got != "settings.display" {
		t.Errorf("another domain's immich-named field moved: %s", got)
	}
}
