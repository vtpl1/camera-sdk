// Package dahua provides a Dahua CGI protocol adapter for camera device management.
package dahua

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/internal/httpx"
)

// Adapter implements the DeviceAdapter interface using Dahua/Amcrest CGI key-value HTTP protocol.
type Adapter struct{}

// New creates a new Dahua CGI adapter.
func New() *Adapter { return &Adapter{} }

// Vendor returns the Dahua vendor type.
func (a *Adapter) Vendor() camera.VendorType { return camera.VendorDahua }

// DeviceInfo retrieves device information via CGI.
func (a *Adapter) DeviceInfo(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.DeviceInfo, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/magicBox.cgi?action=getSystemInfo")
	if err != nil {
		return nil, err
	}

	return &camera.DeviceInfo{
		Manufacturer: "Dahua",
		Model:        kv["deviceType"],
		Firmware:     kv["softwareVersion"],
		SerialNumber: kv["serialNumber"],
		HardwareID:   kv["hardwareVersion"],
	}, nil
}

// StreamProfiles returns available streaming channels.
func (a *Adapter) StreamProfiles(_ context.Context, addr string, creds camera.DeviceCredentials) ([]camera.StreamProfile, error) {
	var profiles []camera.StreamProfile
	for i, label := range []string{"main", "sub"} {
		uri := fmt.Sprintf("rtsp://%s:%s@%s/cam/realmonitor?channel=1&subtype=%d",
			creds.Username, creds.Password, addr, i)
		profiles = append(profiles, camera.StreamProfile{
			ID:       fmt.Sprintf("channel1_subtype%d", i),
			Label:    label,
			Protocol: camera.ProtocolRTSP,
			URI:      uri,
		})
	}
	return profiles, nil
}

// VideoEncoderConfig retrieves video encoder settings for a profile.
func (a *Adapter) VideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string) (*camera.VideoEncoderConfig, error) {
	subtype := "0"
	if strings.Contains(profileID, "1") {
		subtype = "1"
	}

	kv, err := doCGI(ctx, addr, creds, fmt.Sprintf(
		"/cgi-bin/configManager.cgi?action=getConfig&name=Encode[0].MainFormat[%s]", subtype))
	if err != nil {
		return nil, err
	}

	cfg := &camera.VideoEncoderConfig{ProfileID: profileID}
	switch strings.ToUpper(findValue(kv, "Compression")) {
	case "H.264":
		cfg.Codec = camera.CodecH264
	case "H.265":
		cfg.Codec = camera.CodecH265
	}

	_, _ = fmt.Sscanf(findValue(kv, "Width"), "%d", &cfg.Resolution.Width)
	_, _ = fmt.Sscanf(findValue(kv, "Height"), "%d", &cfg.Resolution.Height)
	_, _ = fmt.Sscanf(findValue(kv, "FPS"), "%d", &cfg.FPS)
	_, _ = fmt.Sscanf(findValue(kv, "BitRate"), "%d", &cfg.BitrateKbps)
	_, _ = fmt.Sscanf(findValue(kv, "GOP"), "%d", &cfg.GOPLength)
	_, _ = fmt.Sscanf(findValue(kv, "Quality"), "%d", &cfg.Quality)

	return cfg, nil
}

// SetVideoEncoderConfig applies video encoder settings for a profile.
func (a *Adapter) SetVideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string, cfg *camera.VideoEncoderConfig) error {
	subtype := "0"
	if strings.Contains(profileID, "1") {
		subtype = "1"
	}

	codecStr := "H.264"
	if cfg.Codec == camera.CodecH265 {
		codecStr = "H.265"
	}

	path := fmt.Sprintf("/cgi-bin/configManager.cgi?action=setConfig"+
		"&Encode[0].MainFormat[%s].Video.Compression=%s"+
		"&Encode[0].MainFormat[%s].Video.Width=%d"+
		"&Encode[0].MainFormat[%s].Video.Height=%d"+
		"&Encode[0].MainFormat[%s].Video.FPS=%d"+
		"&Encode[0].MainFormat[%s].Video.BitRate=%d",
		subtype, codecStr, subtype, cfg.Resolution.Width, subtype, cfg.Resolution.Height,
		subtype, cfg.FPS, subtype, cfg.BitrateKbps)

	_, err := doCGI(ctx, addr, creds, path)
	return err
}

// NetworkConfig retrieves network interface settings.
func (a *Adapter) NetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.NetworkConfig, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/configManager.cgi?action=getConfig&name=Network")
	if err != nil {
		return nil, err
	}

	return &camera.NetworkConfig{
		IPAddress:   findValue(kv, "IPAddress"),
		SubnetMask:  findValue(kv, "SubnetMask"),
		Gateway:     findValue(kv, "DefaultGateway"),
		DHCPEnabled: findValue(kv, "DhcpEnable") == "true",
		Hostname:    findValue(kv, "Hostname"),
	}, nil
}

// SetNetworkConfig applies network interface settings.
func (a *Adapter) SetNetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, cfg *camera.NetworkConfig) error {
	dhcp := "false"
	if cfg.DHCPEnabled {
		dhcp = "true"
	}

	path := fmt.Sprintf("/cgi-bin/configManager.cgi?action=setConfig"+
		"&Network.eth0.IPAddress=%s"+
		"&Network.eth0.SubnetMask=%s"+
		"&Network.eth0.DefaultGateway=%s"+
		"&Network.eth0.DhcpEnable=%s",
		cfg.IPAddress, cfg.SubnetMask, cfg.Gateway, dhcp)

	_, err := doCGI(ctx, addr, creds, path)
	return err
}

// ImagingSettings retrieves image quality settings.
func (a *Adapter) ImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.ImagingSettings, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/configManager.cgi?action=getConfig&name=VideoColor[0][0]")
	if err != nil {
		return nil, err
	}

	settings := &camera.ImagingSettings{}
	_, _ = fmt.Sscanf(findValue(kv, "Brightness"), "%f", &settings.Brightness)
	_, _ = fmt.Sscanf(findValue(kv, "Contrast"), "%f", &settings.Contrast)
	_, _ = fmt.Sscanf(findValue(kv, "Saturation"), "%f", &settings.Saturation)
	_, _ = fmt.Sscanf(findValue(kv, "Sharpness"), "%f", &settings.Sharpness)

	return settings, nil
}

// SetImagingSettings applies image quality settings.
func (a *Adapter) SetImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials, settings *camera.ImagingSettings) error {
	path := fmt.Sprintf("/cgi-bin/configManager.cgi?action=setConfig"+
		"&VideoColor[0][0].Brightness=%d"+
		"&VideoColor[0][0].Contrast=%d"+
		"&VideoColor[0][0].Saturation=%d"+
		"&VideoColor[0][0].Sharpness=%d",
		int(settings.Brightness), int(settings.Contrast), int(settings.Saturation), int(settings.Sharpness))

	_, err := doCGI(ctx, addr, creds, path)
	return err
}

// ContinuousMove starts continuous PTZ movement.
func (a *Adapter) ContinuousMove(ctx context.Context, addr string, creds camera.DeviceCredentials, pan, tilt, zoom float64) error {
	path := fmt.Sprintf("/cgi-bin/ptz.cgi?action=start&channel=1&code=Continuously&arg1=%d&arg2=%d&arg3=%d",
		int(pan*100), int(tilt*100), int(zoom*100))
	_, err := doCGI(ctx, addr, creds, path)
	return err
}

// StopPTZ stops PTZ movement.
func (a *Adapter) StopPTZ(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doCGI(ctx, addr, creds, "/cgi-bin/ptz.cgi?action=stop&channel=1&code=Continuously&arg1=0&arg2=0&arg3=0")
	return err
}

// ListPresets returns available PTZ presets.
func (a *Adapter) ListPresets(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.PTZPreset, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/ptz.cgi?action=getPresets&channel=1")
	if err != nil {
		return nil, err
	}

	var presets []camera.PTZPreset
	for key, val := range kv {
		if strings.Contains(key, ".Name") {
			idx := strings.Split(key, "[")
			if len(idx) > 1 {
				id := strings.TrimRight(idx[1], "].")
				presets = append(presets, camera.PTZPreset{ID: id, Name: val})
			}
		}
	}
	return presets, nil
}

// GotoPreset moves the camera to a PTZ preset position.
func (a *Adapter) GotoPreset(ctx context.Context, addr string, creds camera.DeviceCredentials, presetID string) error {
	_, err := doCGI(ctx, addr, creds, fmt.Sprintf("/cgi-bin/ptz.cgi?action=start&channel=1&code=GotoPreset&arg1=0&arg2=%s&arg3=0", presetID))
	return err
}

// SystemTime retrieves the device system clock.
func (a *Adapter) SystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials) (time.Time, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/global.cgi?action=getCurrentTime")
	if err != nil {
		return time.Time{}, err
	}

	t, err := time.Parse("2006-01-02 15:04:05", findValue(kv, "time"))
	if err != nil {
		return time.Time{}, err
	}
	return t, nil
}

// SetSystemTime sets the device system clock.
func (a *Adapter) SetSystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials, t time.Time) error {
	path := fmt.Sprintf("/cgi-bin/global.cgi?action=setCurrentTime&time=%s",
		url.QueryEscape(t.Format("2006-01-02 15:04:05")))
	_, err := doCGI(ctx, addr, creds, path)
	return err
}

// Reboot restarts the device.
func (a *Adapter) Reboot(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doCGI(ctx, addr, creds, "/cgi-bin/magicBox.cgi?action=reboot")
	return err
}

func doCGI(ctx context.Context, addr string, creds camera.DeviceCredentials, path string) (map[string]string, error) {
	reqURL := fmt.Sprintf("http://%s%s", addr, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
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
		return nil, fmt.Errorf("dahua: %w", err)
	}
	return parseCGIResponse(string(data)), nil
}

func parseCGIResponse(body string) map[string]string {
	kv := make(map[string]string)
	for line := range strings.SplitSeq(body, "\r\n") {
		if key, val, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			kv[strings.TrimSpace(key)] = strings.TrimSpace(val)
		}
	}
	return kv
}

func findValue(kv map[string]string, suffix string) string {
	for k, v := range kv {
		if strings.HasSuffix(k, suffix) || strings.HasSuffix(k, "."+suffix) {
			return v
		}
	}
	return kv[suffix]
}

var _ camera.DeviceAdapter = (*Adapter)(nil)
