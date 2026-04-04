package camera

import (
	"context"
	"time"
)

// VendorType identifies known camera vendors for protocol adapter selection.
type VendorType string

const (
	VendorONVIF     VendorType = "onvif"
	VendorHikvision VendorType = "hikvision"
	VendorDahua     VendorType = "dahua"
	VendorReolink   VendorType = "reolink"
	VendorAxis      VendorType = "axis"
	VendorVivotek   VendorType = "vivotek"
	VendorUnknown   VendorType = "unknown"
)

// DeviceAdapter is the unified interface that all vendor protocol adapters implement.
type DeviceAdapter interface {
	// Vendor returns the vendor type this adapter handles.
	Vendor() VendorType

	// DeviceInfo retrieves system information.
	DeviceInfo(ctx context.Context, addr string, creds DeviceCredentials) (*DeviceInfo, error)

	// StreamProfiles retrieves available video stream profiles with URIs.
	StreamProfiles(ctx context.Context, addr string, creds DeviceCredentials) ([]StreamProfile, error)

	// VideoEncoderConfig retrieves the current video encoder configuration.
	VideoEncoderConfig(ctx context.Context, addr string, creds DeviceCredentials, profileID string) (*VideoEncoderConfig, error)

	// SetVideoEncoderConfig updates the video encoder configuration.
	SetVideoEncoderConfig(ctx context.Context, addr string, creds DeviceCredentials, profileID string, cfg *VideoEncoderConfig) error

	// NetworkConfig retrieves device network configuration.
	NetworkConfig(ctx context.Context, addr string, creds DeviceCredentials) (*NetworkConfig, error)

	// SetNetworkConfig updates device network configuration.
	SetNetworkConfig(ctx context.Context, addr string, creds DeviceCredentials, cfg *NetworkConfig) error

	// ImagingSettings retrieves camera imaging/display settings.
	ImagingSettings(ctx context.Context, addr string, creds DeviceCredentials) (*ImagingSettings, error)

	// SetImagingSettings updates camera imaging/display settings.
	SetImagingSettings(ctx context.Context, addr string, creds DeviceCredentials, settings *ImagingSettings) error

	// ContinuousMove starts continuous PTZ movement. Speed ranges: pan/tilt [-1.0, 1.0], zoom [-1.0, 1.0].
	ContinuousMove(ctx context.Context, addr string, creds DeviceCredentials, pan, tilt, zoom float64) error

	// StopPTZ stops all PTZ movement.
	StopPTZ(ctx context.Context, addr string, creds DeviceCredentials) error

	// ListPresets returns configured PTZ presets.
	ListPresets(ctx context.Context, addr string, creds DeviceCredentials) ([]PTZPreset, error)

	// GotoPreset moves the camera to a named preset position.
	GotoPreset(ctx context.Context, addr string, creds DeviceCredentials, presetID string) error

	// SystemTime retrieves the device's current system time.
	SystemTime(ctx context.Context, addr string, creds DeviceCredentials) (time.Time, error)

	// SetSystemTime sets the device's system time.
	SetSystemTime(ctx context.Context, addr string, creds DeviceCredentials, t time.Time) error

	// Reboot initiates a device reboot.
	Reboot(ctx context.Context, addr string, creds DeviceCredentials) error
}

// DeviceCredentials holds plain-text credentials for device access.
type DeviceCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// DeviceInfo holds system information retrieved from a camera.
type DeviceInfo struct {
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	SerialNumber string `json:"serial_number"`
	HardwareID   string `json:"hardware_id"`
	MACAddress   string `json:"mac_address,omitempty"`
}

// VideoEncoderConfig holds video encoder settings.
type VideoEncoderConfig struct {
	ProfileID   string     `json:"profile_id"`
	Codec       Codec      `json:"codec"`
	Resolution  Resolution `json:"resolution"`
	FPS         int        `json:"fps"`
	BitrateKbps int        `json:"bitrate_kbps"`
	GOPLength   int        `json:"gop_length,omitempty"`
	Quality     int        `json:"quality,omitempty"`
	RateControl string     `json:"rate_control,omitempty"`
}

// NetworkConfig holds device network settings.
type NetworkConfig struct {
	IPAddress   string   `json:"ip_address"`
	SubnetMask  string   `json:"subnet_mask"`
	Gateway     string   `json:"gateway"`
	DHCPEnabled bool     `json:"dhcp_enabled"`
	DNS         []string `json:"dns,omitempty"`
	NTPServer   string   `json:"ntp_server,omitempty"`
	Hostname    string   `json:"hostname,omitempty"`
	HTTPPort    int      `json:"http_port,omitempty"`
	HTTPSPort   int      `json:"https_port,omitempty"`
	RTSPPort    int      `json:"rtsp_port,omitempty"`
}

// ImagingSettings holds camera image/display settings.
type ImagingSettings struct {
	Brightness   float64 `json:"brightness"`
	Contrast     float64 `json:"contrast"`
	Saturation   float64 `json:"saturation"`
	Sharpness    float64 `json:"sharpness"`
	Exposure     string  `json:"exposure,omitempty"`
	ExposureTime float64 `json:"exposure_time,omitempty"`
	Gain         float64 `json:"gain,omitempty"`
	IRCutFilter  string  `json:"ir_cut_filter,omitempty"`
	WDR          bool    `json:"wdr,omitempty"`
	WDRLevel     float64 `json:"wdr_level,omitempty"`
	Backlight    string  `json:"backlight,omitempty"`
}

// PTZPreset represents a saved PTZ position.
type PTZPreset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
