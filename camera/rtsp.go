package camera

import (
	"fmt"
	"strings"
)

// RTSPTemplate describes a vendor-specific RTSP URL pattern.
type RTSPTemplate struct {
	// Label describes the stream (e.g. "main", "sub", "third").
	Label string `json:"label"`

	// PathTemplate is the URL path with placeholders:
	//   {channel}  — channel number (1-based, default "1")
	//   {user}     — username
	//   {pass}     — password
	PathTemplate string `json:"path_template"`

	// Port is the RTSP port (0 means use default 554).
	Port int `json:"port,omitempty"`
}

// RTSPVendorInfo holds RTSP URL templates and metadata for a camera vendor.
type RTSPVendorInfo struct {
	// Vendor is the canonical vendor name.
	Vendor string `json:"vendor"`

	// Aliases are manufacturer strings that map to this vendor (OEM brands, etc.).
	Aliases []string `json:"aliases,omitempty"`

	// DefaultPort is the default RTSP port. Zero means 554.
	DefaultPort int `json:"default_port,omitempty"`

	// Auth describes the authentication method ("digest", "basic", "in_url").
	Auth string `json:"auth"`

	// DefaultUser is the common factory default username.
	DefaultUser string `json:"default_user,omitempty"`

	// Templates lists all known RTSP URL patterns, main stream first.
	Templates []RTSPTemplate `json:"templates"`

	// Notes has vendor-specific usage hints.
	Notes string `json:"notes,omitempty"`
}

// SuggestRTSPURLs returns candidate RTSP URLs for the given vendor, host, and
// credentials. It expands all known URL templates for the vendor, with main
// stream URLs listed first. If the vendor is unrecognized, returns nil.
func SuggestRTSPURLs(vendor, host, user, pass string, channel int) []StreamProfile {
	info := LookupRTSPVendor(vendor)
	if info == nil {
		return nil
	}

	if channel <= 0 {
		channel = 1
	}

	var profiles []StreamProfile
	for _, tmpl := range info.Templates {
		port := tmpl.Port
		if port == 0 {
			port = info.DefaultPort
		}
		if port == 0 {
			port = 554
		}

		path := expandTemplate(tmpl.PathTemplate, user, pass, channel)
		uri := fmt.Sprintf("rtsp://%s:%s@%s:%d%s", user, pass, host, port, path)

		profiles = append(profiles, StreamProfile{
			ID:       fmt.Sprintf("%s_%s", vendor, tmpl.Label),
			Label:    tmpl.Label,
			Protocol: ProtocolRTSP,
			URI:      uri,
		})
	}

	return profiles
}

// LookupRTSPVendor returns RTSP URL templates for a vendor name.
// Accepts both canonical names ("hikvision") and manufacturer strings
// ("Hangzhou Hikvision"). Returns nil if unrecognized.
func LookupRTSPVendor(vendor string) *RTSPVendorInfo {
	normalized := NormalizeVendor(vendor)
	if normalized == "" {
		normalized = strings.ToLower(vendor)
	}

	info, ok := rtspVendorDB[normalized]
	if !ok {
		return nil
	}
	return &info
}

// ListRTSPVendors returns the names of all vendors with known RTSP templates.
func ListRTSPVendors() []string {
	vendors := make([]string, 0, len(rtspVendorDB))
	for v := range rtspVendorDB {
		vendors = append(vendors, v)
	}
	return vendors
}

func expandTemplate(tmpl, user, pass string, channel int) string {
	r := strings.NewReplacer(
		"{channel}", fmt.Sprintf("%d", channel),
		"{channel:02d}", fmt.Sprintf("%02d", channel),
		"{user}", user,
		"{pass}", pass,
	)
	return r.Replace(tmpl)
}

// rtspVendorDB is the built-in database of vendor RTSP URL templates.
var rtspVendorDB = map[string]RTSPVendorInfo{
	"hikvision": {
		Vendor:      "hikvision",
		Aliases:     []string{"Hikvision", "HIKVISION", "HikDigital", "LTS", "Laview", "W-Box"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/Streaming/Channels/{channel}01"},
			{Label: "sub", PathTemplate: "/Streaming/Channels/{channel}02"},
			{Label: "third", PathTemplate: "/Streaming/Channels/{channel}03"},
			// Old firmware format.
			{Label: "main-legacy", PathTemplate: "/h264/ch{channel}/main/av_stream"},
			{Label: "sub-legacy", PathTemplate: "/h264/ch{channel}/sub/av_stream"},
		},
		Notes: "Channel ID is 3 digits: first digit = channel number, last two = stream type (01=main, 02=sub). Newer firmware (5.x+) uses /Streaming/Channels/ format.",
	},

	"dahua": {
		Vendor:      "dahua",
		Aliases:     []string{"Dahua", "DAHUA", "Amcrest", "Lorex", "FLIR", "Tiandy"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/cam/realmonitor?channel={channel}&subtype=0"},
			{Label: "sub", PathTemplate: "/cam/realmonitor?channel={channel}&subtype=1"},
			{Label: "third", PathTemplate: "/cam/realmonitor?channel={channel}&subtype=2"},
		},
		Notes: "Used by Dahua, Amcrest, Lorex, FLIR, and Tiandy. Channel starts at 1. Subtype 0=main, 1=sub, 2=extra.",
	},

	"reolink": {
		Vendor:      "reolink",
		Aliases:     []string{"Reolink", "REOLINK"},
		DefaultPort: 554,
		Auth:        "basic",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/Preview_{channel:02d}_main"},
			{Label: "sub", PathTemplate: "/Preview_{channel:02d}_sub"},
		},
		Notes: "Channel numbers are zero-padded two digits (01, 02, etc.).",
	},

	"axis": {
		Vendor:      "axis",
		Aliases:     []string{"Axis", "AXIS"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "root",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/axis-media/media.amp"},
			{Label: "main-h264", PathTemplate: "/axis-media/media.amp?videocodec=h264"},
			{Label: "main-h265", PathTemplate: "/axis-media/media.amp?videocodec=h265"},
		},
		Notes: "Axis uses a single URL with query parameters to control resolution, codec, and FPS. No separate sub stream path.",
	},

	"vivotek": {
		Vendor:      "vivotek",
		Aliases:     []string{"VIVOTEK", "Vivotek"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "root",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/live.sdp"},
			{Label: "sub", PathTemplate: "/live2.sdp"},
			{Label: "third", PathTemplate: "/live3.sdp"},
		},
		Notes: "Older models use live.sdp / live2.sdp. Newer firmware may use /media/video1, /media/video2.",
	},

	"uniview": {
		Vendor:      "uniview",
		Aliases:     []string{"Uniview", "UNV", "uniview"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			// IPC format.
			{Label: "main", PathTemplate: "/media/video1"},
			{Label: "sub", PathTemplate: "/media/video2"},
			{Label: "third", PathTemplate: "/media/video3"},
			// NVR format.
			{Label: "main-nvr", PathTemplate: "/unicast/c{channel}/s0/live"},
			{Label: "sub-nvr", PathTemplate: "/unicast/c{channel}/s1/live"},
		},
		Notes: "IPC uses /media/videoN. NVR uses /unicast/cN/sN/live where s0=main, s1=sub.",
	},

	"hanwha": {
		Vendor:      "hanwha",
		Aliases:     []string{"Hanwha", "Samsung", "Samsung Techwin", "Wisenet"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/profile1/media.smp"},
			{Label: "sub", PathTemplate: "/profile2/media.smp"},
			{Label: "third", PathTemplate: "/profile3/media.smp"},
		},
		Notes: "Profile numbers map to video profiles configured in the camera. Profile 1 is typically MJPEG, Profile 2 is H.264, Profile 3 is H.265.",
	},

	"bosch": {
		Vendor:      "bosch",
		Aliases:     []string{"Bosch", "BOSCH"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "service",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/?inst=1"},
			{Label: "sub", PathTemplate: "/?inst=2"},
			{Label: "main-h264", PathTemplate: "/?inst=1&h26x=4"},
			{Label: "main-h265", PathTemplate: "/?inst=1&h26x=5"},
		},
		Notes: "Uses query parameters. inst selects the encoding stream. h26x: 0=JPEG, 4=H.264, 5=H.265.",
	},

	"pelco": {
		Vendor:      "pelco",
		Aliases:     []string{"Pelco", "PELCO"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/stream1"},
			{Label: "sub", PathTemplate: "/stream2"},
			{Label: "third", PathTemplate: "/stream3"},
		},
	},

	"tplink": {
		Vendor:      "tplink",
		Aliases:     []string{"TP-Link", "TP-LINK", "VIGI", "Tapo"},
		DefaultPort: 554,
		Auth:        "basic",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/stream1"},
			{Label: "sub", PathTemplate: "/stream2"},
		},
		Notes: "Used by both TP-Link VIGI and Tapo cameras. Tapo requires a camera account (separate from cloud account).",
	},

	"verkada": {
		Vendor:      "verkada",
		Aliases:     []string{"Verkada"},
		DefaultPort: 8554,
		Auth:        "basic",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/high"},
			{Label: "sub", PathTemplate: "/standard"},
		},
		Notes: "Cloud-managed. RTSP must be enabled in Verkada Command. Uses non-standard port 8554.",
	},

	"geovision": {
		Vendor:      "geovision",
		Aliases:     []string{"Geovision", "GeoVision", "GV"},
		DefaultPort: 8554,
		Auth:        "basic",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/CH001.sdp"},
			{Label: "main-alt", PathTemplate: "/media/video1/video", Port: 554},
			{Label: "sub-alt", PathTemplate: "/media/video2/video", Port: 554},
		},
		Notes: "URL format varies by model. Some models require RTSP authentication to be disabled.",
	},

	"acti": {
		Vendor:      "acti",
		Aliases:     []string{"ACTi", "ACTI"},
		DefaultPort: 7070,
		Auth:        "basic",
		DefaultUser: "Admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/"},
			{Label: "main-alt", PathTemplate: "/track1"},
			{Label: "sub", PathTemplate: "/track2"},
		},
		Notes: "Uses non-standard port 7070. Username 'Admin' is case-sensitive (capital A).",
	},

	"milesight": {
		Vendor:      "milesight",
		Aliases:     []string{"Milesight", "MILESIGHT"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "//main"},
			{Label: "sub", PathTemplate: "//sub"},
		},
		Notes: "Double forward slash (//main, //sub) is required.",
	},

	"xmeye": {
		Vendor:      "xmeye",
		Aliases:     []string{"XMEye", "Xiongmai", "Besder", "Gadinan", "Smar", "AZISHN", "Jennov"},
		DefaultPort: 554,
		Auth:        "in_url",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/user={user}&password={pass}&channel={channel}&stream=0.sdp?real_stream"},
			{Label: "sub", PathTemplate: "/user={user}&password={pass}&channel={channel}&stream=1.sdp?real_stream"},
		},
		Notes: "Credentials are embedded in the URL path, not HTTP auth headers. Used by hundreds of white-label Chinese camera brands. ONVIF port is typically 8899, media port is 34567.",
	},

	"foscam": {
		Vendor:      "foscam",
		Aliases:     []string{"Foscam", "FOSCAM"},
		DefaultPort: 554,
		Auth:        "basic",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/videoMain"},
			{Label: "sub", PathTemplate: "/videoSub"},
		},
	},

	"wyze": {
		Vendor:      "wyze",
		Aliases:     []string{"Wyze", "WYZE"},
		DefaultPort: 554,
		Auth:        "basic",
		Templates: []RTSPTemplate{
			{Label: "main", PathTemplate: "/live"},
		},
		Notes: "Requires special RTSP beta firmware. Only single stream available.",
	},

	"ipro": {
		Vendor:      "ipro",
		Aliases:     []string{"i-PRO", "iPRO", "Panasonic", "Panasonic i-PRO"},
		DefaultPort: 554,
		Auth:        "digest",
		DefaultUser: "admin",
		Templates: []RTSPTemplate{
			// Current models (WV-S, WV-X, WV-U series).
			{Label: "main", PathTemplate: "/MediaInput/stream_1"},
			{Label: "sub", PathTemplate: "/MediaInput/stream_2"},
			{Label: "third", PathTemplate: "/MediaInput/stream_3"},
			{Label: "fourth", PathTemplate: "/MediaInput/stream_4"},
			// Codec-specific paths (older integrations).
			{Label: "main-h264", PathTemplate: "/MediaInput/h264/stream_1"},
			{Label: "sub-h264", PathTemplate: "/MediaInput/h264/stream_2"},
			// Legacy Panasonic models (BB-HCM, BL-C, WV-NP, WV-SW).
			{Label: "main-legacy", PathTemplate: "/nphMpeg4/g726-640x480"},
		},
		Notes: "Formerly Panasonic i-PRO. WV-S/WV-X support 4 streams, WV-U typically 2. Multi-sensor models (WV-S8530, WV-X8570) append /ch_{n} for per-channel access. Newer firmware requires password set on activation; older default is admin/12345.",
	},
}
