package schema

import (
	"maps"
	"slices"

	"github.com/ygelfand/libcountertop/pkg/say"
)

type Apps struct {
	Order  []string `json:"order"`
	Dock   []string `json:"dock"`
	Hidden []string `json:"hidden"`
	// Sections moves apps between the Apps screen's sections, by app ID; an app
	// left out sits in its own.
	Sections map[string]string `json:"sections,omitempty"`
	// Groups are the Apps screen's sections, in order; none means the built-in ones.
	Groups []AppGroup `json:"groups,omitempty"`
	// Icons is how large the Apps screen draws icons, at most; it shrinks them to fit.
	Icons AppIcons `json:"icons,omitempty"`
}

// AppIcons is the size of the Apps screen's icons.
type AppIcons string

const (
	AppIconsSmall  AppIcons = "small"
	AppIconsMedium AppIcons = "medium"
	AppIconsLarge  AppIcons = "large"
)

func AppIconSizes() []AppIcons { return []AppIcons{AppIconsSmall, AppIconsMedium, AppIconsLarge} }

func (s AppIcons) Label() string { return say.T("apps.icons." + string(s)) }

// AppGroup is a section of the Apps screen. A built-in one with no Name keeps its
// translated name.
type AppGroup struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Color string `json:"color,omitempty"`
}

const (
	AppPlayer     = "player"
	AppCalls      = "calls"
	AppMirror     = "mirror"
	AppShopping   = "shopping"
	AppCalendar   = "calendar"
	AppRadio      = "radio"
	AppMusic      = "music"
	AppRadar      = "radar"
	AppAlarms     = "alarms"
	AppCameras    = "cameras"
	AppLights     = "lights"
	AppSwitches   = "switches"
	AppDoorbell   = "doorbell"
	AppHomeAlarm  = "homealarm"
	AppPhotos     = "photos"
	AppPlex       = "plex"
	AppJellyfin   = "jellyfin"
	AppTwitch     = "twitch"
	AppRecipes    = "recipes"
	AppStreamHub  = "streamhub"
	AppThermostat = "thermostat"
	AppTimers     = "timers"
	AppTV         = "tv"
	AppWeb        = "web"
	AppYouTube    = "youtube"
	AppIPTV       = "iptv"
)

func DefaultApps() Apps { return Apps{Dock: []string{AppPlayer, AppCalls}, Icons: AppIconsMedium} }

func (a Apps) Clone() Apps {
	a.Order = slices.Clone(a.Order)
	a.Dock = slices.Clone(a.Dock)
	a.Hidden = slices.Clone(a.Hidden)
	a.Sections = maps.Clone(a.Sections)
	a.Groups = slices.Clone(a.Groups)
	return a
}
