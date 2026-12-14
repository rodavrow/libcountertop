package cast

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const NSSetup = "urn:x-cast:com.google.cast.setup"

const (
	TypeEurekaInfo  = "eureka_info"
	TypeAppDeviceID = "get_app_device_id"
	TypeOffer       = "offer"
)

// The Google Home app asks for its app-device id under this app id.
const HomeApp = "E8C28D3C"

var ErrUnknownApp = errors.New("cast: no app-device id for this app")

type AppDevice struct {
	ID          string `json:"app_device_id"`
	Certificate string `json:"certificate"`
	SignedData  string `json:"signed_data"`
}

// What a stock Lenovo Smart Display 10 on 1.56.285116 reports.
const (
	EurekaVersion = 12
	CastBuild     = "1.56.285116"
	BuildVersion  = "285116"
	BuildType     = 2
)

const SetupDone = 60

type Eureka struct {
	Name              string  `json:"name"`
	Version           int     `json:"version"`
	BuildVersion      string  `json:"build_version"`
	CastBuildRevision string  `json:"cast_build_revision"`
	UDN               string  `json:"ssdp_udn"`
	IP                string  `json:"ip_address,omitempty"`
	Locale            string  `json:"locale"`
	Timezone          string  `json:"timezone,omitempty"`
	Connected         bool    `json:"connected"`
	Ethernet          bool    `json:"ethernet_connected"`
	HasUpdate         bool    `json:"has_update"`
	SetupState        int     `json:"setup_state"`
	TOSAccepted       bool    `json:"tos_accepted"`
	Uptime            float64 `json:"uptime"`
	OptIn             OptIn   `json:"opt_in"`

	DeviceInfo DeviceInfo `json:"device_info"`
	BuildInfo  BuildInfo  `json:"build_info"`
	Multizone  Multizone  `json:"multizone"`
	Net        Net        `json:"net"`
	Setup      Setup      `json:"setup"`
	Settings   Settings   `json:"settings"`
	Sign       *Sign      `json:"sign,omitempty"`
}

type Net struct {
	Ethernet bool   `json:"ethernet_connected"`
	IP       string `json:"ip_address,omitempty"`
	Online   bool   `json:"online"`
}

type Setup struct {
	SetupState  int        `json:"setup_state"`
	TOSAccepted bool       `json:"tos_accepted"`
	Stats       SetupStats `json:"stats"`
}

type SetupStats struct {
	CheckConnectivity int `json:"num_check_connectivity"`
	InitialEurekaInfo int `json:"num_initial_eureka_info"`
	ObtainIP          int `json:"num_obtain_ip"`
}

type Settings struct {
	ControlNotifications int    `json:"control_notifications"`
	Locale               string `json:"locale"`
	NetworkStandby       int    `json:"network_standby"`
	TimeFormat           int    `json:"time_format"`
	Timezone             string `json:"timezone,omitempty"`
	WakeOnCast           int    `json:"wake_on_cast"`
}

type Sign struct {
	Certificate       string   `json:"certificate"`
	IntermediateCerts []string `json:"intermediate_certs"`
	Nonce             string   `json:"nonce"`
	SignedData        string   `json:"signed_data"`
	SignedData2       string   `json:"signed_data2"`
}

// Stock devices sign this text with the device key: signed_data over SHA-1, signed_data2 over SHA-256.
func (e Eureka) SignedText(nonce string) string {
	d := e.DeviceInfo
	return strings.Join([]string{e.Name, d.UDN, d.HotspotBSSID, d.PublicKey, nonce}, ",")
}

// The Google Home app rejects a nonce that is not 16 characters.
type OptIn struct {
	Crash    bool `json:"crash"`
	Opencast bool `json:"opencast"`
	Stats    bool `json:"stats"`
}

type DeviceInfo struct {
	CloudDeviceID string       `json:"cloud_device_id"`
	Manufacturer  string       `json:"manufacturer"`
	ModelName     string       `json:"model_name"`
	ProductName   string       `json:"product_name"`
	UDN           string       `json:"ssdp_udn"`
	HotspotBSSID  string       `json:"hotspot_bssid,omitempty"`
	PublicKey     string       `json:"public_key,omitempty"`
	Environment   string       `json:"environment"`
	Uptime        float64      `json:"uptime"`
	Capabilities  Capabilities `json:"capabilities"`
}

type Capabilities struct {
	CloudGroupsSupported        bool `json:"cloud_groups_supported"`
	DisplaySupported            bool `json:"display_supported"`
	MultizoneSupported          bool `json:"multizone_supported"`
	SetGroupAudioDelaySupported bool `json:"set_group_audio_delay_supported"`
}

type BuildInfo struct {
	BuildType         int    `json:"build_type"`
	CastBuildRevision string `json:"cast_build_revision"`
	SystemBuildNumber string `json:"system_build_number"`
}

type Multizone struct {
	AudioOutputDelay     float64          `json:"audio_output_delay"`
	AudioOutputDelayHDMI float64          `json:"audio_output_delay_hdmi"`
	AudioOutputDelayOEM  float64          `json:"audio_output_delay_oem"`
	AuxInGroup           string           `json:"aux_in_group"`
	DynamicGroups        []any            `json:"dynamic_groups"`
	Groups               []MultizoneGroup `json:"groups"`
	MultichannelStatus   int              `json:"multichannel_status"`
}

// A stock device returns these only when asked for by path.
var groups = []string{"device_info", "build_info", "multizone", "net", "setup", "settings", "sign"}

func NewEureka(d Device, manufacturer, system string) Eureka {
	return Eureka{
		Name:              d.Name,
		Version:           EurekaVersion,
		BuildVersion:      BuildVersion,
		CastBuildRevision: CastBuild,
		UDN:               d.UDN(),
		Locale:            "en-US",
		Connected:         true,
		SetupState:        SetupDone,
		TOSAccepted:       true,
		DeviceInfo: DeviceInfo{
			CloudDeviceID: d.CloudID(),
			Manufacturer:  manufacturer,
			ModelName:     d.Model,
			ProductName:   d.Model,
			UDN:           d.UDN(),
			Environment:   "home",
			Capabilities: Capabilities{
				CloudGroupsSupported:        true,
				DisplaySupported:            d.Profile.Display,
				MultizoneSupported:          true,
				SetGroupAudioDelaySupported: true,
			},
		},
		BuildInfo: BuildInfo{
			BuildType:         BuildType,
			CastBuildRevision: CastBuild,
			SystemBuildNumber: system,
		},
		Multizone: Multizone{DynamicGroups: []any{}, Groups: []MultizoneGroup{}},
		Net:       Net{Online: true},
		Setup:     Setup{SetupState: SetupDone, TOSAccepted: true},
		Settings: Settings{
			ControlNotifications: 1,
			Locale:               "en-US",
			TimeFormat:           1,
			WakeOnCast:           1,
		},
	}
}

func (e *Eureka) Place(ip, timezone string, uptime float64) {
	e.IP, e.Net.IP = ip, ip
	e.Timezone, e.Settings.Timezone = timezone, timezone
	e.Uptime, e.DeviceInfo.Uptime = uptime, uptime
}

func (e Eureka) Select(params []string) map[string]any {
	raw, _ := json.Marshal(e)
	var all map[string]any
	_ = json.Unmarshal(raw, &all)

	if len(params) == 0 {
		for _, g := range groups {
			delete(all, g)
		}
		return all
	}

	out := map[string]any{}
	for _, p := range params {
		copyPath(all, out, strings.Split(p, "."))
	}
	return out
}

func (e Eureka) Answer(params []string, sign func(*Eureka) error) map[string]any {
	asked := slices.ContainsFunc(params, func(p string) bool {
		return p == "sign" || strings.HasPrefix(p, "sign.")
	})
	if asked && sign != nil {
		signed := e
		if sign(&signed) == nil {
			e = signed
		}
	}
	return e.Select(params)
}

func copyPath(from, to map[string]any, path []string) {
	v, ok := from[path[0]]
	if !ok {
		return
	}
	if len(path) == 1 {
		to[path[0]] = v
		return
	}
	sub, ok := v.(map[string]any)
	if !ok {
		return
	}
	next, ok := to[path[0]].(map[string]any)
	if !ok {
		next = map[string]any{}
	}
	copyPath(sub, next, path[1:])
	if len(next) > 0 {
		to[path[0]] = next
	}
}

// ssdp_udn and the mDNS host spell the id as a dashed UUID.
func (d Device) UDN() string {
	if len(d.ID) != 32 {
		return d.ID
	}
	return fmt.Sprintf(
		"%s-%s-%s-%s-%s",
		d.ID[0:8],
		d.ID[8:12],
		d.ID[12:16],
		d.ID[16:20],
		d.ID[20:32],
	)
}

type setupRequest struct {
	Type      string          `json:"type"`
	RequestID int             `json:"request_id"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type setupResponse struct {
	Type           string `json:"type"`
	RequestID      int    `json:"request_id"`
	ResponseCode   int    `json:"response_code"`
	ResponseString string `json:"response_string"`
	Data           any    `json:"data,omitempty"`
}

func params(data json.RawMessage) []string {
	var asList struct {
		Params []string `json:"params"`
	}
	if json.Unmarshal(data, &asList) == nil {
		return asList.Params
	}
	var asString struct {
		Params string `json:"params"`
	}
	if json.Unmarshal(data, &asString) == nil && asString.Params != "" {
		return strings.Split(asString.Params, ",")
	}
	return nil
}

func (r *Receiver) setup(m Message) ([]Message, error) {
	var req setupRequest
	if err := json.Unmarshal([]byte(m.Payload), &req); err != nil {
		return nil, fmt.Errorf("cast: a setup message: %w", err)
	}
	if r.Setup != nil {
		r.Setup(req.Type, req.Data)
	}
	switch {
	case req.Type == TypeEurekaInfo:
		var data any = struct{}{}
		if r.Eureka != nil {
			data = r.Eureka().Answer(params(req.Data), r.Sign)
		}
		return setupReply(m, req, data)
	case req.Type == TypeAppDeviceID && r.AppDevice != nil:
		var ask struct {
			AppID string `json:"app_id"`
		}
		if err := json.Unmarshal(req.Data, &ask); err != nil {
			return nil, fmt.Errorf("cast: a get_app_device_id request: %w", err)
		}
		d, err := r.AppDevice(ask.AppID)
		if err != nil {
			return nil, nil
		}
		return setupReply(m, req, d)
	case req.Type == TypeOffer:
		return setupAnswer(m, req, http.StatusNotFound, nil)
	case req.Type == TypeJoinGroup && r.JoinGroup != nil,
		(req.Type == TypeLeaveGroup || req.Type == TypeDisbandGroup) && r.LeaveGroup != nil:
		return r.multizone(m, req)
	}
	if r.Unspoken != nil {
		r.Unspoken(m.Namespace, req.Type)
	}
	return nil, nil
}

func setupReply(m Message, req setupRequest, data any) ([]Message, error) {
	return setupAnswer(m, req, http.StatusOK, data)
}

func setupAnswer(m Message, req setupRequest, status int, data any) ([]Message, error) {
	body, err := json.Marshal(setupResponse{
		Type:           req.Type,
		RequestID:      req.RequestID,
		ResponseCode:   status,
		ResponseString: http.StatusText(status),
		Data:           data,
	})
	if err != nil {
		return nil, err
	}
	return []Message{reply(m, NSSetup, string(body))}, nil
}
