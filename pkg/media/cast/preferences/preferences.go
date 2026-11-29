package preferences

type YouTube struct {
	Device, Music, Video, TV string
	Skip                     []string
	OnDemand                 bool
	KeepPlaying              bool
}
type Settings struct {
	YouTube YouTube
}
type Provider struct {
	Read   func() Settings
	Save   func(device, music, video, tv string) error
	Prefix string
}

func (p Provider) Settings() Settings {
	if p.Read != nil {
		return p.Read()
	}
	return Settings{YouTube: YouTube{Skip: []string{"sponsor"}}}
}

func (p Provider) SaveScreens(device, music, video, tv string) error {
	if p.Save != nil {
		return p.Save(device, music, video, tv)
	}
	return nil
}

func (p Provider) RequestIDPrefix() string {
	if p.Prefix != "" {
		return p.Prefix
	}
	return "countertop"
}
