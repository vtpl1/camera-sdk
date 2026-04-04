// Package camera defines domain models for camera management, discovery,
// and vendor-agnostic device control.
package camera

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Status represents the operational state of a camera.
type Status string

const (
	StatusOnline   Status = "online"
	StatusOffline  Status = "offline"
	StatusDegraded Status = "degraded"
	StatusUnknown  Status = "unknown"
)

// ONVIFProfile represents supported ONVIF profiles.
type ONVIFProfile string

const (
	ProfileS ONVIFProfile = "S" // Streaming
	ProfileG ONVIFProfile = "G" // Recording
	ProfileT ONVIFProfile = "T" // Advanced streaming
	ProfileM ONVIFProfile = "M" // Metadata/analytics
)

// StreamProtocol represents the video stream transport.
type StreamProtocol string

const (
	ProtocolRTSP StreamProtocol = "rtsp"
	ProtocolRTMP StreamProtocol = "rtmp"
	ProtocolSRT  StreamProtocol = "srt"
	ProtocolHLS  StreamProtocol = "hls"
)

// Codec represents video compression.
type Codec string

const (
	CodecH264  Codec = "h264"
	CodecH265  Codec = "h265"
	CodecH265P Codec = "h265+"
	CodecMJPEG Codec = "mjpeg"
)

// StreamProfile holds configuration for a single video stream from a camera.
type StreamProfile struct {
	ID          string           `json:"id"`
	Label       string           `json:"label"`
	Protocol    StreamProtocol   `json:"protocol"`
	URI         string           `json:"uri"`
	Codec       Codec            `json:"codec"`
	Resolution  Resolution       `json:"resolution"`
	FPS         int              `json:"fps"`
	BitrateKbps int              `json:"bitrate_kbps"`
	Multicast   *MulticastConfig `json:"multicast,omitempty"`
}

// Resolution represents video dimensions.
type Resolution struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// String returns the resolution as "WxH".
func (r Resolution) String() string {
	return fmt.Sprintf("%dx%d", r.Width, r.Height)
}

// MulticastConfig holds multicast streaming parameters.
type MulticastConfig struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	TTL     int    `json:"ttl"`
}

// Credentials stores camera access credentials.
type Credentials struct {
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	VaultPath string `json:"vault_path,omitempty"`
}

// Location holds camera geospatial data.
type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Altitude  float64 `json:"altitude,omitempty"`
	Floor     string  `json:"floor,omitempty"`
	Zone      string  `json:"zone,omitempty"`
}

// PTZCapabilities describes camera pan-tilt-zoom features.
type PTZCapabilities struct {
	Supported      bool `json:"supported"`
	ContinuousPan  bool `json:"continuous_pan"`
	ContinuousTilt bool `json:"continuous_tilt"`
	ContinuousZoom bool `json:"continuous_zoom"`
	AbsoluteMove   bool `json:"absolute_move"`
	RelativeMove   bool `json:"relative_move"`
	PresetCount    int  `json:"preset_count"`
}

// Camera is the core domain entity representing a surveillance camera.
type Camera struct {
	ID              uuid.UUID         `json:"id"`
	SiteID          uuid.UUID         `json:"site_id"`
	GroupID         uuid.UUID         `json:"group_id,omitzero"`
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Manufacturer    string            `json:"manufacturer"`
	Model           string            `json:"model"`
	FirmwareVersion string            `json:"firmware_version"`
	SerialNumber    string            `json:"serial_number,omitempty"`
	MACAddress      string            `json:"mac_address"`
	IPAddress       string            `json:"ip_address"`
	ONVIFPort       int               `json:"onvif_port"`
	Profiles        []ONVIFProfile    `json:"profiles"`
	Streams         []StreamProfile   `json:"streams"`
	Credentials     Credentials       `json:"credentials"`
	Location        *Location         `json:"location,omitempty"`
	PTZ             PTZCapabilities   `json:"ptz"`
	EdgeAnalytics   bool              `json:"edge_analytics"`
	Status          Status            `json:"status"`
	LastSeen        time.Time         `json:"last_seen"`
	Tags            map[string]string `json:"tags,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// New creates a Camera with defaults.
func New(siteID uuid.UUID, name, ip string, onvifPort int) *Camera {
	now := time.Now().UTC()
	return &Camera{
		ID:        uuid.New(),
		SiteID:    siteID,
		Name:      name,
		IPAddress: ip,
		ONVIFPort: onvifPort,
		Status:    StatusUnknown,
		Tags:      make(map[string]string),
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// IsOnline returns true if the camera is operational.
func (c *Camera) IsOnline() bool {
	return c.Status == StatusOnline || c.Status == StatusDegraded
}

// HasProfile checks if the camera supports a given ONVIF profile.
func (c *Camera) HasProfile(p ONVIFProfile) bool {
	return slices.Contains(c.Profiles, p)
}

// MainStream returns the primary stream profile (highest resolution).
func (c *Camera) MainStream() *StreamProfile {
	if len(c.Streams) == 0 {
		return nil
	}
	best := &c.Streams[0]
	for i := 1; i < len(c.Streams); i++ {
		s := &c.Streams[i]
		if s.Resolution.Width*s.Resolution.Height > best.Resolution.Width*best.Resolution.Height {
			best = s
		}
	}
	return best
}

// SubStream returns the lowest resolution stream (for analytics/thumbnails).
func (c *Camera) SubStream() *StreamProfile {
	if len(c.Streams) == 0 {
		return nil
	}
	worst := &c.Streams[0]
	for i := 1; i < len(c.Streams); i++ {
		s := &c.Streams[i]
		if s.Resolution.Width*s.Resolution.Height < worst.Resolution.Width*worst.Resolution.Height {
			worst = s
		}
	}
	return worst
}
