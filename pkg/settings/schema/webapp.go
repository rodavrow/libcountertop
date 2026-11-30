package schema

// WebApp is one web page, such as a self-hosted service, opened full screen from the apps.
type WebApp struct {
	Name  string `json:"name,omitempty"`
	URL   string `json:"url,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Scale int    `json:"scale,omitempty"`
}

const (
	WebAppIcon     = "mdi:web"
	WebAppScaleMin = 50
	WebAppScaleMax = 150
	webAppScale    = 100
)

func DefaultWebApp() WebApp { return WebApp{Icon: WebAppIcon, Scale: webAppScale} }
