// Package vivotek provides a Vivotek CGI protocol adapter for camera device management.
package vivotek

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/internal/httpx"
)

// Adapter implements the DeviceAdapter interface using Vivotek's VAPIX-like
// CGI API with HTTP Digest authentication.
type Adapter struct{}

// New creates a new Vivotek CGI adapter.
func New() *Adapter { return &Adapter{} }

// Vendor returns the Vivotek vendor type.
func (a *Adapter) Vendor() camera.VendorType { return camera.VendorVivotek }

// DeviceInfo retrieves device information via CGI.
func (a *Adapter) DeviceInfo(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.DeviceInfo, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/admin/getparam.cgi?system_info_modelname&system_info_serialnumber&system_info_firmwareversion&system_info_macaddress")
	if err != nil {
		return nil, err
	}

	return &camera.DeviceInfo{
		Manufacturer: "VIVOTEK",
		Model:        findValue(kv, "system_info_modelname"),
		Firmware:     findValue(kv, "system_info_firmwareversion"),
		SerialNumber: findValue(kv, "system_info_serialnumber"),
		MACAddress:   findValue(kv, "system_info_macaddress"),
	}, nil
}

// StreamProfiles returns available streaming channels.
func (a *Adapter) StreamProfiles(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.StreamProfile, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/admin/getparam.cgi?network_rtsp")
	if err != nil {
		return nil, err
	}

	port := findValue(kv, "network_rtsp_port")
	if port == "" {
		port = "554"
	}

	type streamEntry struct {
		index      int
		accessName string
	}
	var entries []streamEntry
	for k, v := range kv {
		if !strings.HasSuffix(k, "_accessname") || v == "" {
			continue
		}
		if strings.Contains(k, "_c0_") {
			continue
		}
		var idx int
		if _, err := fmt.Sscanf(k, "network_rtsp_s%d_accessname", &idx); err != nil {
			continue
		}
		entries = append(entries, streamEntry{index: idx, accessName: v})
	}
	slices.SortFunc(entries, func(a, b streamEntry) int { return a.index - b.index })

	if len(entries) == 0 {
		return nil, nil
	}

	var codecParams []string
	for _, e := range entries {
		codecParams = append(codecParams,
			fmt.Sprintf("videoin_c0_s%d_codectype", e.index),
			fmt.Sprintf("videoin_c0_s%d_resolution", e.index),
		)
	}
	// Codec/resolution lookup is best-effort; on failure we still return the
	// stream profiles with empty codec/resolution fields.
	codecKV, codecErr := doCGI(ctx, addr, creds, "/cgi-bin/admin/getparam.cgi?"+strings.Join(codecParams, "&"))
	if codecErr != nil {
		codecKV = nil
	}

	var profiles []camera.StreamProfile
	for i, e := range entries {
		label := "main"
		if i > 0 {
			label = "sub"
		}

		uri := fmt.Sprintf("rtsp://%s:%s/%s", addr, port, e.accessName)

		var codec camera.Codec
		if codecKV != nil {
			switch strings.ToLower(findValue(codecKV, fmt.Sprintf("videoin_c0_s%d_codectype", e.index))) {
			case "h264":
				codec = camera.CodecH264
			case "h265":
				codec = camera.CodecH265
			case "mjpeg":
				codec = camera.CodecMJPEG
			}
		}

		var res camera.Resolution
		if codecKV != nil {
			resStr := findValue(codecKV, fmt.Sprintf("videoin_c0_s%d_resolution", e.index))
			if parts := strings.Split(resStr, "x"); len(parts) == 2 {
				_, _ = fmt.Sscanf(parts[0], "%d", &res.Width)
				_, _ = fmt.Sscanf(parts[1], "%d", &res.Height)
			}
		}

		profiles = append(profiles, camera.StreamProfile{
			ID:         fmt.Sprintf("s%d", e.index),
			Label:      label,
			Protocol:   camera.ProtocolRTSP,
			URI:        uri,
			Codec:      codec,
			Resolution: res,
		})
	}

	return profiles, nil
}

// VideoEncoderConfig retrieves video encoder settings for a profile.
func (a *Adapter) VideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string) (*camera.VideoEncoderConfig, error) {
	idx := 0
	_, _ = fmt.Sscanf(profileID, "s%d", &idx)
	prefix := fmt.Sprintf("videoin_c0_s%d", idx)

	kv, err := doCGI(ctx, addr, creds, fmt.Sprintf("/cgi-bin/admin/getparam.cgi?%s", prefix))
	if err != nil {
		return nil, err
	}

	cfg := &camera.VideoEncoderConfig{ProfileID: profileID}
	codecStr := findValue(kv, prefix+"_codectype")
	switch strings.ToLower(codecStr) {
	case "h264":
		cfg.Codec = camera.CodecH264
		_, _ = fmt.Sscanf(findValue(kv, prefix+"_h264_maxframe"), "%d", &cfg.FPS)
		_, _ = fmt.Sscanf(findValue(kv, prefix+"_h264_bitrate"), "%d", &cfg.BitrateKbps)
		cfg.BitrateKbps /= 1000
	case "h265":
		cfg.Codec = camera.CodecH265
		_, _ = fmt.Sscanf(findValue(kv, prefix+"_h265_maxframe"), "%d", &cfg.FPS)
		_, _ = fmt.Sscanf(findValue(kv, prefix+"_h265_bitrate"), "%d", &cfg.BitrateKbps)
		cfg.BitrateKbps /= 1000
	}

	resStr := findValue(kv, prefix+"_resolution")
	if parts := strings.Split(resStr, "x"); len(parts) == 2 {
		_, _ = fmt.Sscanf(parts[0], "%d", &cfg.Resolution.Width)
		_, _ = fmt.Sscanf(parts[1], "%d", &cfg.Resolution.Height)
	}

	return cfg, nil
}

// SetVideoEncoderConfig applies video encoder settings for a profile.
func (a *Adapter) SetVideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string, cfg *camera.VideoEncoderConfig) error {
	idx := 0
	_, _ = fmt.Sscanf(profileID, "s%d", &idx)
	prefix := fmt.Sprintf("videoin_c0_s%d", idx)

	codec := strings.ToLower(string(cfg.Codec))
	params := fmt.Sprintf("%s_resolution=%dx%d&%s_%s_maxframe=%d&%s_%s_bitrate=%d",
		prefix, cfg.Resolution.Width, cfg.Resolution.Height,
		prefix, codec, cfg.FPS,
		prefix, codec, cfg.BitrateKbps*1000)

	_, err := doCGI(ctx, addr, creds, fmt.Sprintf("/cgi-bin/admin/setparam.cgi?%s", params))
	return err
}

// NetworkConfig retrieves network interface settings.
func (a *Adapter) NetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.NetworkConfig, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/admin/getparam.cgi?network")
	if err != nil {
		return nil, err
	}
	return &camera.NetworkConfig{
		IPAddress:   findValue(kv, "network_ipaddress"),
		SubnetMask:  findValue(kv, "network_subnetmask"),
		Gateway:     findValue(kv, "network_defaultgateway"),
		DHCPEnabled: findValue(kv, "network_bootproto") == "dhcp",
		Hostname:    findValue(kv, "network_hostname"),
	}, nil
}

// SetNetworkConfig is not supported on Vivotek devices.
func (a *Adapter) SetNetworkConfig(_ context.Context, _ string, _ camera.DeviceCredentials, _ *camera.NetworkConfig) error {
	return fmt.Errorf("SetNetworkConfig not supported on Vivotek")
}

// ImagingSettings retrieves image quality settings.
func (a *Adapter) ImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.ImagingSettings, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/admin/getparam.cgi?videoin_c0_s0")
	if err != nil {
		return nil, err
	}
	settings := &camera.ImagingSettings{}
	_, _ = fmt.Sscanf(findValue(kv, "videoin_c0_s0_brightness"), "%f", &settings.Brightness)
	_, _ = fmt.Sscanf(findValue(kv, "videoin_c0_s0_contrast"), "%f", &settings.Contrast)
	_, _ = fmt.Sscanf(findValue(kv, "videoin_c0_s0_saturation"), "%f", &settings.Saturation)
	_, _ = fmt.Sscanf(findValue(kv, "videoin_c0_s0_sharpness"), "%f", &settings.Sharpness)
	return settings, nil
}

// SetImagingSettings applies image quality settings.
func (a *Adapter) SetImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials, settings *camera.ImagingSettings) error {
	params := fmt.Sprintf("videoin_c0_s0_brightness=%d&videoin_c0_s0_contrast=%d&videoin_c0_s0_saturation=%d&videoin_c0_s0_sharpness=%d",
		int(settings.Brightness), int(settings.Contrast), int(settings.Saturation), int(settings.Sharpness))
	_, err := doCGI(ctx, addr, creds, fmt.Sprintf("/cgi-bin/admin/setparam.cgi?%s", params))
	return err
}

// ContinuousMove starts continuous PTZ movement.
func (a *Adapter) ContinuousMove(ctx context.Context, addr string, creds camera.DeviceCredentials, pan, tilt, _ float64) error {
	_, err := doCGI(ctx, addr, creds, fmt.Sprintf("/cgi-bin/camctrl/camctrl.cgi?move=%s&speedpan=%d&speedtilt=%d",
		ptzDirection(pan, tilt), abs(int(pan*5)), abs(int(tilt*5))))
	return err
}

// StopPTZ stops PTZ movement.
func (a *Adapter) StopPTZ(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doCGI(ctx, addr, creds, "/cgi-bin/camctrl/camctrl.cgi?move=stop")
	return err
}

// ListPresets returns available PTZ presets.
func (a *Adapter) ListPresets(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.PTZPreset, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/camctrl/camctrl.cgi?getpresets")
	if err != nil {
		return nil, err
	}
	var presets []camera.PTZPreset
	for k, v := range kv {
		if strings.HasPrefix(k, "preset_i") && strings.HasSuffix(k, "_name") {
			id := strings.TrimSuffix(strings.TrimPrefix(k, "preset_"), "_name")
			presets = append(presets, camera.PTZPreset{ID: id, Name: v})
		}
	}
	return presets, nil
}

// GotoPreset moves the camera to a PTZ preset position.
func (a *Adapter) GotoPreset(ctx context.Context, addr string, creds camera.DeviceCredentials, presetID string) error {
	_, err := doCGI(ctx, addr, creds, fmt.Sprintf("/cgi-bin/camctrl/camctrl.cgi?recall=%s", presetID))
	return err
}

// SystemTime retrieves the device system clock.
func (a *Adapter) SystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials) (time.Time, error) {
	kv, err := doCGI(ctx, addr, creds, "/cgi-bin/admin/getparam.cgi?system_datetime")
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse("2006/01/02 15:04:05", findValue(kv, "system_datetime"))
	if err != nil {
		return time.Now().UTC(), nil
	}
	return t, nil
}

// SetSystemTime is not supported on Vivotek devices.
func (a *Adapter) SetSystemTime(_ context.Context, _ string, _ camera.DeviceCredentials, _ time.Time) error {
	return fmt.Errorf("SetSystemTime not supported on Vivotek")
}

// Reboot restarts the device.
func (a *Adapter) Reboot(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doCGI(ctx, addr, creds, "/cgi-bin/admin/remotereboot.cgi")
	return err
}

func doCGI(ctx context.Context, addr string, creds camera.DeviceCredentials, path string) (map[string]string, error) {
	url := fmt.Sprintf("http://%s%s", addr, path)
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		challenge := resp.Header.Get("WWW-Authenticate")
		if strings.HasPrefix(challenge, "Digest ") {
			resp, err = doDigest(ctx, client, url, creds.Username, creds.Password, challenge)
			if err != nil {
				return nil, err
			}
		} else {
			var req2 *http.Request
			req2, err = http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return nil, err
			}
			req2.SetBasicAuth(creds.Username, creds.Password)
			resp, err = client.Do(req2)
			if err != nil {
				return nil, err
			}
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("401 unauthorized")
	}

	data, err := httpx.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("vivotek: %w", err)
	}
	return parseKV(string(data)), nil
}

func doDigest(ctx context.Context, client *http.Client, url, username, password, challenge string) (*http.Response, error) {
	params := parseChallenge(challenge)
	realm := params["realm"]
	nonce := params["nonce"]
	qop := params["qop"]
	opaque := params["opaque"]

	cnonceBytes := make([]byte, 8)
	_, _ = rand.Read(cnonceBytes)
	cnonce := hex.EncodeToString(cnonceBytes)
	nc := "00000001"

	ha1 := md5hex(username + ":" + realm + ":" + password)
	ha2 := md5hex("GET:" + url)

	var response string
	if qop != "" {
		response = md5hex(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":auth:" + ha2)
	} else {
		response = md5hex(ha1 + ":" + nonce + ":" + ha2)
	}

	authHeader := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`,
		username, realm, nonce, url, response)
	if qop != "" {
		authHeader += fmt.Sprintf(`, qop=auth, nc=%s, cnonce="%s"`, nc, cnonce)
	}
	if opaque != "" {
		authHeader += fmt.Sprintf(`, opaque="%s"`, opaque)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authHeader)
	return client.Do(req)
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func parseChallenge(header string) map[string]string {
	params := make(map[string]string)
	s := strings.TrimPrefix(header, "Digest ")
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		params[key] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return params
}

func parseKV(body string) map[string]string {
	kv := make(map[string]string)
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, "="); ok {
			v = strings.Trim(strings.TrimSpace(v), "'\"")
			kv[strings.TrimSpace(k)] = v
		}
	}
	return kv
}

func findValue(kv map[string]string, key string) string {
	if v, ok := kv[key]; ok {
		return v
	}
	return ""
}

func ptzDirection(pan, tilt float64) string {
	switch {
	case pan > 0 && tilt > 0:
		return "upright"
	case pan < 0 && tilt > 0:
		return "upleft"
	case pan > 0 && tilt < 0:
		return "downright"
	case pan < 0 && tilt < 0:
		return "downleft"
	case pan > 0:
		return "right"
	case pan < 0:
		return "left"
	case tilt > 0:
		return "up"
	case tilt < 0:
		return "down"
	default:
		return "stop"
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

var _ camera.DeviceAdapter = (*Adapter)(nil)
