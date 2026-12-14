package webapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/system/firmware"
)

type updater struct {
	offer             firmware.Offer
	upgrade           firmware.Upgrade
	checked, installs int
}

func (*updater) Version() string             { return "1.0.0" }
func (*updater) Channel() string             { return "custom" }
func (u *updater) Offer() firmware.Offer     { return u.offer }
func (u *updater) Upgrade() firmware.Upgrade { return u.upgrade }
func (u *updater) CheckLater()               { u.checked++ }
func (u *updater) InstallLater()             { u.installs++ }

func TestFirmwareNeedsTheFirmware(t *testing.T) {
	a, settings := controlFixture(t)
	if w := controlRequest(
		a,
		http.MethodGet,
		"/firmware",
		"",
		nil,
		settings.v.Password,
	); w.Code != http.StatusNotFound {
		t.Errorf("firmware without one = %d, want 404", w.Code)
	}
}

func TestFirmwareChecksAndInstalls(t *testing.T) {
	a, settings := controlFixture(t)
	u := &updater{offer: firmware.Offer{Finding: firmware.Current}}
	a.o.Firmware = u
	pass := settings.v.Password

	if w := controlRequest(
		a,
		http.MethodGet,
		"/firmware",
		"",
		nil,
		"",
	); w.Code != http.StatusUnauthorized {
		t.Errorf("firmware signed out = %d, want 401", w.Code)
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/firmware/install",
		"",
		nil,
		pass,
	); w.Code != http.StatusConflict ||
		u.installs != 0 {
		t.Errorf(
			"install with nothing offered = %d, %d installs; want 409, none",
			w.Code,
			u.installs,
		)
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/firmware/check",
		"",
		nil,
		pass,
	); w.Code != http.StatusNoContent ||
		u.checked != 1 {
		t.Errorf("check = %d, %d checks; want 204, one", w.Code, u.checked)
	}

	u.offer = firmware.Offer{
		Finding: firmware.Available,
		Release: firmware.Release{Version: "1.1.0"},
	}
	w := controlRequest(a, http.MethodGet, "/firmware", "", nil, pass)
	var got firmwareReply
	if w.Code != http.StatusOK || json.NewDecoder(w.Body).Decode(&got) != nil {
		t.Fatalf("firmware = %d: %s", w.Code, w.Body.String())
	}
	if got.Version != "1.0.0" || got.Channel != "custom" || got.Finding != "available" ||
		got.Available == nil || got.Available.Version != "1.1.0" || got.Installing != nil {
		t.Errorf("firmware = %+v", got)
	}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/firmware/install",
		"",
		nil,
		pass,
	); w.Code != http.StatusNoContent ||
		u.installs != 1 {
		t.Errorf("install = %d, %d installs; want 204, one", w.Code, u.installs)
	}

	u.upgrade = firmware.Upgrade{Version: "1.1.0", At: 0.4}
	if w := controlRequest(
		a,
		http.MethodPost,
		"/firmware/install",
		"",
		nil,
		pass,
	); w.Code != http.StatusConflict ||
		u.installs != 1 {
		t.Errorf(
			"install while installing = %d, %d installs; want 409, still one",
			w.Code,
			u.installs,
		)
	}
	w = controlRequest(a, http.MethodGet, "/firmware", "", nil, pass)
	got = firmwareReply{}
	if json.NewDecoder(w.Body).Decode(&got) != nil || got.Installing == nil ||
		got.Installing.At != 0.4 {
		t.Errorf("firmware while installing = %+v", got)
	}
}
