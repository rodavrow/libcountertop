package jellyfin

import (
	"strconv"
	"strings"
)

type Decoder struct {
	Width, Height int
}

const decodedBits = 8

type profileCondition struct {
	Condition  string
	Property   string
	Value      string
	IsRequired bool
}

type directPlay struct {
	Container  string
	Type       string
	VideoCodec string `json:",omitempty"`
	AudioCodec string `json:",omitempty"`
}

type transcoding struct {
	Container           string
	Type                string
	VideoCodec          string `json:",omitempty"`
	AudioCodec          string
	Protocol            string
	Context             string
	MaxAudioChannels    string `json:",omitempty"`
	MinSegments         int    `json:",omitempty"`
	BreakOnNonKeyFrames bool
	Conditions          []profileCondition `json:",omitempty"`
}

type codecProfile struct {
	Type       string
	Codec      string
	Conditions []profileCondition
}

type subtitleProfile struct {
	Format string
	Method string
}

type deviceProfile struct {
	Name                string
	DirectPlayProfiles  []directPlay
	TranscodingProfiles []transcoding
	CodecProfiles       []codecProfile
	SubtitleProfiles    []subtitleProfile
}

var directPlays = []directPlay{
	{
		Container:  "mkv",
		Type:       "Video",
		VideoCodec: "h264,hevc",
		AudioCodec: "aac,opus,mp3,flac,vorbis",
	},
	{Container: "mp4,m4v,mov", Type: "Video", VideoCodec: "h264,hevc", AudioCodec: "aac,opus,mp3"},
	{Container: "webm", Type: "Video", VideoCodec: "h264", AudioCodec: "aac,opus,vorbis"},
	{Container: "mp3", Type: "Audio", AudioCodec: "mp3"},
	{Container: "flac", Type: "Audio", AudioCodec: "flac"},
	{Container: "m4a,mp4,aac", Type: "Audio", AudioCodec: "aac"},
	{Container: "ogg,opus,webm", Type: "Audio", AudioCodec: "opus,vorbis"},
}

var subtitleFormats = []string{
	"srt", "subrip", "ass", "ssa", "vtt", "webvtt", "pgs", "pgssub", "dvdsub", "dvbsub", "sub",
	"smi", "ttml", "mov_text",
}

func (d Decoder) profile(name string) deviceProfile {
	limits := []profileCondition{{
		Condition: "LessThanEqual", Property: "VideoBitDepth",
		Value: strconv.Itoa(decodedBits), IsRequired: true,
	}}
	if d.Width > 0 {
		limits = append(limits, profileCondition{
			Condition: "LessThanEqual", Property: "Width", Value: strconv.Itoa(d.Width),
			IsRequired: true,
		})
	}
	if d.Height > 0 {
		limits = append(limits, profileCondition{
			Condition: "LessThanEqual", Property: "Height", Value: strconv.Itoa(d.Height),
			IsRequired: true,
		})
	}
	p := deviceProfile{
		Name:               name,
		DirectPlayProfiles: directPlays,
		TranscodingProfiles: []transcoding{
			{
				Container: "ts", Type: "Video", VideoCodec: "h264", AudioCodec: "aac",
				Protocol: "hls", Context: "Streaming", MaxAudioChannels: "2", MinSegments: 1,
				BreakOnNonKeyFrames: true,
			},
			{
				Container: "mp3", Type: "Audio", AudioCodec: "mp3", Protocol: "http",
				Context: "Streaming", MaxAudioChannels: "2",
			},
		},
	}
	for _, codec := range []string{"h264", "hevc"} {
		p.CodecProfiles = append(p.CodecProfiles, codecProfile{
			Type: "Video", Codec: codec, Conditions: limits,
		})
	}
	for _, f := range subtitleFormats {
		p.SubtitleProfiles = append(
			p.SubtitleProfiles,
			subtitleProfile{Format: f, Method: "Encode"},
		)
	}
	return p
}

var containerTypes = map[string]string{
	"mkv":  "video/x-matroska",
	"mp4":  "video/mp4",
	"m4v":  "video/mp4",
	"mov":  "video/mp4",
	"webm": "video/webm",
}

func videoType(container string) (string, bool) {
	for c := range strings.SplitSeq(strings.ToLower(container), ",") {
		if t, ok := containerTypes[strings.TrimSpace(c)]; ok {
			return t, true
		}
	}
	return "", false
}

func trackType(container string) string {
	switch firstContainer(container) {
	case "flac":
		return "audio/flac"
	case "mp4", "m4a", "aac":
		return "audio/mp4"
	case "ogg", "opus", "webm":
		return "audio/ogg"
	}
	return "audio/mpeg"
}
