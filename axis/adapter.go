// Package axis implements the Axis camera vendor adapter.
package axis

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/internal/httpx"
)

// Adapter implements the DeviceAdapter interface using Axis VAPIX CGI protocol.
type Adapter struct{}

// New creates an Axis adapter.
func New() *Adapter { return &Adapter{} }

// Vendor returns the vendor name.
func (a *Adapter) Vendor() camera.VendorType { return camera.VendorAxis }

// DeviceInfo retrieves device information.
func (a *Adapter) DeviceInfo(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.DeviceInfo, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/basicdeviceinfo.cgi?action=getAllProperties")
	if err != nil {
		kv, err = doVAPIX(ctx, addr, creds, "/axis-cgi/param.cgi?action=list&group=Brand")
		if err != nil {
			return nil, err
		}
	}

	return &camera.DeviceInfo{
		Manufacturer: "Axis",
		Model:        findVAPIXValue(kv, "ProdNbr", "Brand.ProdNbr"),
		Firmware:     findVAPIXValue(kv, "Version", "Brand.Version"),
		SerialNumber: findVAPIXValue(kv, "SerialNumber", "Brand.SerialNumber"),
		HardwareID:   findVAPIXValue(kv, "HardwareID", "Properties.System.HardwareID"),
	}, nil
}

// StreamProfiles returns available stream profiles.
func (a *Adapter) StreamProfiles(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.StreamProfile, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/param.cgi?action=list&group=StreamProfile")
	if err != nil {
		return []camera.StreamProfile{
			{
				ID:       "profile_1",
				Label:    "main",
				Protocol: camera.ProtocolRTSP,
				URI:      fmt.Sprintf("rtsp://%s:%s@%s/axis-media/media.amp?streamprofile=Quality", creds.Username, creds.Password, addr),
			},
			{
				ID:       "profile_2",
				Label:    "sub",
				Protocol: camera.ProtocolRTSP,
				URI:      fmt.Sprintf("rtsp://%s:%s@%s/axis-media/media.amp?streamprofile=Bandwidth", creds.Username, creds.Password, addr),
			},
		}, nil
	}

	var profiles []camera.StreamProfile
	profileNames := findVAPIXValues(kv, "Name")
	for i, name := range profileNames {
		label := "main"
		if i > 0 {
			label = "sub"
		}

		profiles = append(profiles, camera.StreamProfile{
			ID:       fmt.Sprintf("profile_%d", i+1),
			Label:    label,
			Protocol: camera.ProtocolRTSP,
			URI:      fmt.Sprintf("rtsp://%s:%s@%s/axis-media/media.amp?streamprofile=%s", creds.Username, creds.Password, addr, name),
		})
	}
	return profiles, nil
}

// VideoEncoderConfig returns the video encoder configuration.
func (a *Adapter) VideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string) (*camera.VideoEncoderConfig, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/param.cgi?action=list&group=Image.I0")
	if err != nil {
		return nil, err
	}

	cfg := &camera.VideoEncoderConfig{ProfileID: profileID}

	switch strings.ToUpper(findVAPIXValue(kv, "VideoCodec", "Codec")) {
	case "H264":
		cfg.Codec = camera.CodecH264
	case "H265":
		cfg.Codec = camera.CodecH265
	case "MJPEG":
		cfg.Codec = camera.CodecMJPEG
	}

	if parts := strings.Split(findVAPIXValue(kv, "Resolution"), "x"); len(parts) == 2 {
		_, _ = fmt.Sscanf(parts[0], "%d", &cfg.Resolution.Width)
		_, _ = fmt.Sscanf(parts[1], "%d", &cfg.Resolution.Height)
	}

	_, _ = fmt.Sscanf(findVAPIXValue(kv, "MaxFrameRate", "FPS"), "%d", &cfg.FPS)
	_, _ = fmt.Sscanf(findVAPIXValue(kv, "MaxBitrate"), "%d", &cfg.BitrateKbps)
	_, _ = fmt.Sscanf(findVAPIXValue(kv, "GOVLength"), "%d", &cfg.GOPLength)

	return cfg, nil
}

// SetVideoEncoderConfig updates the video encoder configuration.
func (a *Adapter) SetVideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, _ string, cfg *camera.VideoEncoderConfig) error {
	params := fmt.Sprintf("Image.I0.Appearance.Resolution=%dx%d&Image.I0.Stream.FPS=%d&Image.I0.Stream.MaxBitrate=%d",
		cfg.Resolution.Width, cfg.Resolution.Height, cfg.FPS, cfg.BitrateKbps)
	_, err := doVAPIX(ctx, addr, creds, fmt.Sprintf("/axis-cgi/param.cgi?action=update&%s", params))
	return err
}

// NetworkConfig returns the network configuration.
func (a *Adapter) NetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.NetworkConfig, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/param.cgi?action=list&group=Network")
	if err != nil {
		return nil, err
	}

	return &camera.NetworkConfig{
		IPAddress:   findVAPIXValue(kv, "IPAddress"),
		SubnetMask:  findVAPIXValue(kv, "SubnetMask"),
		Gateway:     findVAPIXValue(kv, "DefaultRouter"),
		DHCPEnabled: findVAPIXValue(kv, "BootProto") == "dhcp",
		Hostname:    findVAPIXValue(kv, "HostName"),
	}, nil
}

// SetNetworkConfig updates the network configuration.
func (a *Adapter) SetNetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, cfg *camera.NetworkConfig) error {
	bootProto := "none"
	if cfg.DHCPEnabled {
		bootProto = "dhcp"
	}

	params := fmt.Sprintf("Network.BootProto=%s&Network.IPAddress=%s&Network.SubnetMask=%s",
		bootProto, cfg.IPAddress, cfg.SubnetMask)
	_, err := doVAPIX(ctx, addr, creds, fmt.Sprintf("/axis-cgi/param.cgi?action=update&%s", params))
	return err
}

// ImagingSettings returns the imaging settings.
func (a *Adapter) ImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.ImagingSettings, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/param.cgi?action=list&group=ImageSource.I0.Sensor")
	if err != nil {
		return nil, err
	}

	settings := &camera.ImagingSettings{}
	_, _ = fmt.Sscanf(findVAPIXValue(kv, "Brightness"), "%f", &settings.Brightness)
	_, _ = fmt.Sscanf(findVAPIXValue(kv, "ColorLevel"), "%f", &settings.Saturation)
	_, _ = fmt.Sscanf(findVAPIXValue(kv, "Contrast"), "%f", &settings.Contrast)
	_, _ = fmt.Sscanf(findVAPIXValue(kv, "Sharpness"), "%f", &settings.Sharpness)
	settings.Exposure = findVAPIXValue(kv, "ExposureControl")
	settings.WDR = findVAPIXValue(kv, "WDR") == "on"

	return settings, nil
}

// SetImagingSettings updates the imaging settings.
func (a *Adapter) SetImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials, settings *camera.ImagingSettings) error {
	params := fmt.Sprintf("ImageSource.I0.Sensor.Brightness=%d&ImageSource.I0.Sensor.Contrast=%d&ImageSource.I0.Sensor.ColorLevel=%d&ImageSource.I0.Sensor.Sharpness=%d",
		int(settings.Brightness), int(settings.Contrast), int(settings.Saturation), int(settings.Sharpness))
	_, err := doVAPIX(ctx, addr, creds, fmt.Sprintf("/axis-cgi/param.cgi?action=update&%s", params))
	return err
}

// ContinuousMove starts a continuous PTZ movement.
func (a *Adapter) ContinuousMove(ctx context.Context, addr string, creds camera.DeviceCredentials, pan, tilt, zoom float64) error {
	path := fmt.Sprintf("/axis-cgi/com/ptz.cgi?continuouspantiltmove=%d,%d&continuouszoommove=%d",
		int(pan*100), int(tilt*100), int(zoom*100))
	_, err := doVAPIX(ctx, addr, creds, path)
	return err
}

// StopPTZ stops all PTZ movement.
func (a *Adapter) StopPTZ(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doVAPIX(ctx, addr, creds, "/axis-cgi/com/ptz.cgi?continuouspantiltmove=0,0&continuouszoommove=0")
	return err
}

// ListPresets returns all PTZ presets.
func (a *Adapter) ListPresets(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.PTZPreset, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/com/ptz.cgi?query=presetposall")
	if err != nil {
		return nil, err
	}

	var presets []camera.PTZPreset
	for key, val := range kv {
		if id, ok := strings.CutPrefix(key, "presetposno"); ok {
			presets = append(presets, camera.PTZPreset{ID: id, Name: val})
		}
	}
	return presets, nil
}

// GotoPreset moves to a named PTZ preset.
func (a *Adapter) GotoPreset(ctx context.Context, addr string, creds camera.DeviceCredentials, presetID string) error {
	_, err := doVAPIX(ctx, addr, creds, fmt.Sprintf("/axis-cgi/com/ptz.cgi?gotoserverpresetno=%s", presetID))
	return err
}

// SystemTime returns the device system time.
func (a *Adapter) SystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials) (time.Time, error) {
	kv, err := doVAPIX(ctx, addr, creds, "/axis-cgi/param.cgi?action=list&group=Time")
	if err != nil {
		return time.Time{}, err
	}

	t, err := time.Parse("2006-01-02 15:04:05", findVAPIXValue(kv, "OSDDateTime"))
	if err != nil {
		return time.Now().UTC(), nil
	}
	return t, nil
}

// SetSystemTime updates the device system time.
func (a *Adapter) SetSystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials, t time.Time) error {
	_, err := doVAPIX(ctx, addr, creds, fmt.Sprintf(
		"/axis-cgi/param.cgi?action=update&Time.OSDDateTime=%s",
		t.Format("2006-01-02 15:04:05")))
	return err
}

// Reboot restarts the device.
func (a *Adapter) Reboot(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doVAPIX(ctx, addr, creds, "/axis-cgi/restart.cgi")
	return err
}

func doVAPIX(ctx context.Context, addr string, creds camera.DeviceCredentials, path string) (map[string]string, error) {
	url := fmt.Sprintf("http://%s%s", addr, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(creds.Username, creds.Password)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("401 unauthorized")
	}

	data, err := httpx.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("axis: %w", err)
	}
	return parseVAPIXResponse(string(data)), nil
}

func parseVAPIXResponse(body string) map[string]string {
	kv := make(map[string]string)
	for line := range strings.SplitSeq(body, "\n") {
		if key, val, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			kv[strings.TrimSpace(key)] = strings.TrimSpace(val)
		}
	}
	return kv
}

func findVAPIXValue(kv map[string]string, keys ...string) string {
	for _, key := range keys {
		if v, ok := kv[key]; ok {
			return v
		}
		for k, v := range kv {
			if strings.HasSuffix(k, "."+key) || strings.HasSuffix(k, key) {
				return v
			}
		}
	}
	return ""
}

func findVAPIXValues(kv map[string]string, suffix string) []string {
	var vals []string
	for k, v := range kv {
		if strings.HasSuffix(k, "."+suffix) {
			vals = append(vals, v)
		}
	}
	return vals
}

var _ camera.DeviceAdapter = (*Adapter)(nil)
