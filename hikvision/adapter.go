// Package hikvision provides a Hikvision ISAPI protocol adapter for camera device management.
package hikvision

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/internal/httpx"
)

// Adapter implements the DeviceAdapter interface using Hikvision ISAPI REST/XML protocol.
type Adapter struct{}

// New creates a new Hikvision ISAPI adapter.
func New() *Adapter { return &Adapter{} }

// Vendor returns the Hikvision vendor type.
func (a *Adapter) Vendor() camera.VendorType { return camera.VendorHikvision }

// DeviceInfo retrieves device information via ISAPI.
func (a *Adapter) DeviceInfo(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.DeviceInfo, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", "/ISAPI/System/deviceInfo", nil)
	if err != nil {
		return nil, err
	}

	type devInfoXML struct {
		XMLName         xml.Name `xml:"DeviceInfo"`
		DeviceName      string   `xml:"deviceName"`
		DeviceID        string   `xml:"deviceID"`
		Model           string   `xml:"model"`
		SerialNumber    string   `xml:"serialNumber"`
		MACAddress      string   `xml:"macAddress"`
		FirmwareVersion string   `xml:"firmwareVersion"`
		HardwareVersion string   `xml:"hardwareVersion"`
	}
	var devXML devInfoXML
	if err := xml.Unmarshal(data, &devXML); err != nil {
		return nil, fmt.Errorf("hikvision: decode device info: %w", err)
	}

	return &camera.DeviceInfo{
		Manufacturer: "Hikvision",
		Model:        devXML.Model,
		Firmware:     devXML.FirmwareVersion,
		SerialNumber: devXML.SerialNumber,
		HardwareID:   devXML.HardwareVersion,
		MACAddress:   devXML.MACAddress,
	}, nil
}

// StreamProfiles returns available streaming channels.
func (a *Adapter) StreamProfiles(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.StreamProfile, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", "/ISAPI/Streaming/channels", nil)
	if err != nil {
		return nil, err
	}

	type channelXML struct {
		ID          string `xml:"id"`
		ChannelName string `xml:"channelName"`
	}
	type channelListXML struct {
		Channels []channelXML `xml:"StreamingChannel"`
	}
	var channels channelListXML
	if err := xml.Unmarshal(data, &channels); err != nil {
		return nil, fmt.Errorf("hikvision: decode streaming channels: %w", err)
	}

	var profiles []camera.StreamProfile
	for _, ch := range channels.Channels {
		label := "main"
		if strings.Contains(ch.ID, "02") || strings.Contains(strings.ToLower(ch.ChannelName), "sub") {
			label = "sub"
		}

		uri := fmt.Sprintf("rtsp://%s:%s@%s/Streaming/Channels/%s",
			creds.Username, creds.Password, addr, ch.ID)

		profiles = append(profiles, camera.StreamProfile{
			ID:       ch.ID,
			Label:    label,
			Protocol: camera.ProtocolRTSP,
			URI:      uri,
		})
	}
	return profiles, nil
}

// VideoEncoderConfig retrieves video encoder settings for a profile.
func (a *Adapter) VideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string) (*camera.VideoEncoderConfig, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", fmt.Sprintf("/ISAPI/Streaming/channels/%s", profileID), nil)
	if err != nil {
		return nil, err
	}

	type videoXML struct {
		Codec     string `xml:"Video>videoCodecType"`
		Width     int    `xml:"Video>videoResolutionWidth"`
		Height    int    `xml:"Video>videoResolutionHeight"`
		FPS       int    `xml:"Video>maxFrameRate"`
		Bitrate   int    `xml:"Video>constantBitRate"`
		GOPLength int    `xml:"Video>GovLength"`
		Quality   int    `xml:"Video>fixedQuality"`
	}
	var v videoXML
	if err := xml.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("hikvision: decode video encoder: %w", err)
	}

	codec := camera.CodecH264
	if strings.Contains(strings.ToLower(v.Codec), "265") {
		codec = camera.CodecH265
	}

	return &camera.VideoEncoderConfig{
		ProfileID:   profileID,
		Codec:       codec,
		Resolution:  camera.Resolution{Width: v.Width, Height: v.Height},
		FPS:         v.FPS / 100,
		BitrateKbps: v.Bitrate,
		GOPLength:   v.GOPLength,
		Quality:     v.Quality,
	}, nil
}

// SetVideoEncoderConfig applies video encoder settings for a profile.
func (a *Adapter) SetVideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string, cfg *camera.VideoEncoderConfig) error {
	codecStr := "H.264"
	if cfg.Codec == camera.CodecH265 {
		codecStr = "H.265"
	}

	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<StreamingChannel>
	<Video>
		<videoCodecType>%s</videoCodecType>
		<videoResolutionWidth>%d</videoResolutionWidth>
		<videoResolutionHeight>%d</videoResolutionHeight>
		<maxFrameRate>%d</maxFrameRate>
		<constantBitRate>%d</constantBitRate>
		<GovLength>%d</GovLength>
	</Video>
</StreamingChannel>`, codecStr, cfg.Resolution.Width, cfg.Resolution.Height,
		cfg.FPS*100, cfg.BitrateKbps, cfg.GOPLength)

	_, err := doISAPI(ctx, addr, creds, "PUT", fmt.Sprintf("/ISAPI/Streaming/channels/%s", profileID), strings.NewReader(body))
	return err
}

// NetworkConfig retrieves network interface settings.
func (a *Adapter) NetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.NetworkConfig, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", "/ISAPI/System/Network/interfaces/1", nil)
	if err != nil {
		return nil, err
	}

	type networkXML struct {
		IP       string `xml:"IPAddress>ipAddress"`
		Mask     string `xml:"IPAddress>subnetMask"`
		Gateway  string `xml:"IPAddress>DefaultGateway>ipAddress"`
		DHCP     bool   `xml:"IPAddress>addressingType"`
		Hostname string `xml:"Discovery>UPnP>name"`
	}
	var n networkXML
	if err := xml.Unmarshal(data, &n); err != nil {
		return nil, fmt.Errorf("hikvision: decode network interface: %w", err)
	}

	return &camera.NetworkConfig{
		IPAddress:   n.IP,
		SubnetMask:  n.Mask,
		Gateway:     n.Gateway,
		DHCPEnabled: n.DHCP,
		Hostname:    n.Hostname,
	}, nil
}

// SetNetworkConfig applies network interface settings.
func (a *Adapter) SetNetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, cfg *camera.NetworkConfig) error {
	addrType := "static"
	if cfg.DHCPEnabled {
		addrType = "dynamic"
	}

	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<NetworkInterface>
	<IPAddress>
		<addressingType>%s</addressingType>
		<ipAddress>%s</ipAddress>
		<subnetMask>%s</subnetMask>
	</IPAddress>
</NetworkInterface>`, addrType, cfg.IPAddress, cfg.SubnetMask)

	_, err := doISAPI(ctx, addr, creds, "PUT", "/ISAPI/System/Network/interfaces/1", strings.NewReader(body))
	return err
}

// ImagingSettings retrieves image quality settings.
func (a *Adapter) ImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.ImagingSettings, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", "/ISAPI/Image/channels/1", nil)
	if err != nil {
		return nil, err
	}

	type imageXML struct {
		Brightness int `xml:"ImageChannel>brightnessLevel"`
		Contrast   int `xml:"ImageChannel>contrastLevel"`
		Saturation int `xml:"ImageChannel>saturationLevel"`
		Sharpness  int `xml:"ImageChannel>sharpnessLevel"`
	}
	var img imageXML
	if err := xml.Unmarshal(data, &img); err != nil {
		return nil, fmt.Errorf("hikvision: decode imaging settings: %w", err)
	}

	return &camera.ImagingSettings{
		Brightness: float64(img.Brightness),
		Contrast:   float64(img.Contrast),
		Saturation: float64(img.Saturation),
		Sharpness:  float64(img.Sharpness),
	}, nil
}

// SetImagingSettings applies image quality settings.
func (a *Adapter) SetImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials, settings *camera.ImagingSettings) error {
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<ImageChannel>
	<brightnessLevel>%d</brightnessLevel>
	<contrastLevel>%d</contrastLevel>
	<saturationLevel>%d</saturationLevel>
	<sharpnessLevel>%d</sharpnessLevel>
</ImageChannel>`, int(settings.Brightness), int(settings.Contrast), int(settings.Saturation), int(settings.Sharpness))

	_, err := doISAPI(ctx, addr, creds, "PUT", "/ISAPI/Image/channels/1", strings.NewReader(body))
	return err
}

// ContinuousMove starts continuous PTZ movement.
func (a *Adapter) ContinuousMove(ctx context.Context, addr string, creds camera.DeviceCredentials, pan, tilt, zoom float64) error {
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<PTZData><pan>%d</pan><tilt>%d</tilt><zoom>%d</zoom></PTZData>`,
		int(pan*100), int(tilt*100), int(zoom*100))

	_, err := doISAPI(ctx, addr, creds, "PUT", "/ISAPI/PTZCtrl/channels/1/continuous", strings.NewReader(body))
	return err
}

// StopPTZ stops PTZ movement.
func (a *Adapter) StopPTZ(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	body := `<?xml version="1.0" encoding="UTF-8"?><PTZData><pan>0</pan><tilt>0</tilt><zoom>0</zoom></PTZData>`
	_, err := doISAPI(ctx, addr, creds, "PUT", "/ISAPI/PTZCtrl/channels/1/continuous", strings.NewReader(body))
	return err
}

// ListPresets returns available PTZ presets.
func (a *Adapter) ListPresets(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.PTZPreset, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", "/ISAPI/PTZCtrl/channels/1/presets", nil)
	if err != nil {
		return nil, err
	}

	type presetXML struct {
		ID   string `xml:"id"`
		Name string `xml:"presetName"`
	}
	type presetListXML struct {
		Presets []presetXML `xml:"PTZPreset"`
	}
	var presets presetListXML
	if err := xml.Unmarshal(data, &presets); err != nil {
		return nil, fmt.Errorf("hikvision: decode presets: %w", err)
	}

	var result []camera.PTZPreset
	for _, p := range presets.Presets {
		result = append(result, camera.PTZPreset{ID: p.ID, Name: p.Name})
	}
	return result, nil
}

// GotoPreset moves the camera to a PTZ preset position.
func (a *Adapter) GotoPreset(ctx context.Context, addr string, creds camera.DeviceCredentials, presetID string) error {
	_, err := doISAPI(ctx, addr, creds, "PUT", fmt.Sprintf("/ISAPI/PTZCtrl/channels/1/presets/%s/goto", presetID), nil)
	return err
}

// SystemTime retrieves the device system clock.
func (a *Adapter) SystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials) (time.Time, error) {
	data, err := doISAPI(ctx, addr, creds, "GET", "/ISAPI/System/time", nil)
	if err != nil {
		return time.Time{}, err
	}

	type timeXML struct {
		LocalTime string `xml:"localTime"`
	}
	var t timeXML
	if err = xml.Unmarshal(data, &t); err != nil {
		return time.Time{}, fmt.Errorf("hikvision: decode system time: %w", err)
	}

	parsed, err := time.Parse("2006-01-02T15:04:05Z", t.LocalTime)
	if err != nil {
		parsed, _ = time.Parse("2006-01-02T15:04:05", t.LocalTime)
	}
	return parsed, nil
}

// SetSystemTime sets the device system clock.
func (a *Adapter) SetSystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials, t time.Time) error {
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<Time><timeMode>manual</timeMode><localTime>%s</localTime></Time>`,
		t.Format("2006-01-02T15:04:05Z"))

	_, err := doISAPI(ctx, addr, creds, "PUT", "/ISAPI/System/time", strings.NewReader(body))
	return err
}

// Reboot restarts the device.
func (a *Adapter) Reboot(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doISAPI(ctx, addr, creds, "PUT", "/ISAPI/System/reboot", nil)
	return err
}

func doISAPI(ctx context.Context, addr string, creds camera.DeviceCredentials, method, path string, body io.Reader) ([]byte, error) {
	url := fmt.Sprintf("http://%s%s", addr, path)
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(creds.Username, creds.Password)
	req.Header.Set("Content-Type", "application/xml")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("401 unauthorized")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("isapi error: %d", resp.StatusCode)
	}

	return httpx.ReadAll(resp.Body)
}

var _ camera.DeviceAdapter = (*Adapter)(nil)
