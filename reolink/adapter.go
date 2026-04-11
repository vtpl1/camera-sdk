// Package reolink implements the Reolink camera vendor adapter.
package reolink

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/internal/httpx"
)

// Adapter implements the DeviceAdapter interface using Reolink JSON RPC over HTTP.
type Adapter struct{}

// New creates a Reolink adapter.
func New() *Adapter { return &Adapter{} }

// Vendor returns the vendor name.
func (a *Adapter) Vendor() camera.VendorType { return camera.VendorReolink }

// DeviceInfo retrieves device information.
func (a *Adapter) DeviceInfo(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.DeviceInfo, error) {
	resp, err := doRPC(ctx, addr, creds, "GetDevInfo", nil)
	if err != nil {
		return nil, err
	}

	devInfo, err := nestedMap(resp, "value", "DevInfo")
	if err != nil {
		return nil, fmt.Errorf("reolink: GetDevInfo: %w", err)
	}

	return &camera.DeviceInfo{
		Manufacturer: "Reolink",
		Model:        strVal(devInfo, "model"),
		Firmware:     strVal(devInfo, "firmVer"),
		SerialNumber: strVal(devInfo, "serial"),
		HardwareID:   strVal(devInfo, "hardVer"),
	}, nil
}

// StreamProfiles returns available stream profiles.
func (a *Adapter) StreamProfiles(_ context.Context, addr string, creds camera.DeviceCredentials) ([]camera.StreamProfile, error) {
	var profiles []camera.StreamProfile
	for i, label := range []string{"main", "sub"} {
		streamType := "main"
		if i == 1 {
			streamType = "sub"
		}
		uri := fmt.Sprintf("rtsp://%s:%s@%s/h264Preview_01_%s",
			creds.Username, creds.Password, addr, streamType)
		profiles = append(profiles, camera.StreamProfile{
			ID:       fmt.Sprintf("ch0_%s", streamType),
			Label:    label,
			Protocol: camera.ProtocolRTSP,
			URI:      uri,
		})
	}
	return profiles, nil
}

// VideoEncoderConfig retrieves the video encoder configuration.
func (a *Adapter) VideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string) (*camera.VideoEncoderConfig, error) {
	resp, err := doRPC(ctx, addr, creds, "GetEnc", map[string]any{"channel": 0})
	if err != nil {
		return nil, err
	}

	enc, err := nestedMap(resp, "value", "Enc")
	if err != nil {
		return nil, fmt.Errorf("reolink: GetEnc: %w", err)
	}

	streamKey := "mainStream"
	if profileID == "sub" {
		streamKey = "subStream"
	}
	stream, ok := enc[streamKey].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("reolink: GetEnc: missing %s", streamKey)
	}

	codec := camera.CodecH264
	if strVal(stream, "video") == "h265" {
		codec = camera.CodecH265
	}

	cfg := &camera.VideoEncoderConfig{
		ProfileID:   profileID,
		Codec:       codec,
		FPS:         intVal(stream, "frameRate"),
		BitrateKbps: intVal(stream, "bitRate"),
	}
	if size, ok := stream["size"].(map[string]any); ok {
		cfg.Resolution.Width = intVal(size, "width")
		cfg.Resolution.Height = intVal(size, "height")
	}

	return cfg, nil
}

// SetVideoEncoderConfig updates the video encoder configuration.
func (a *Adapter) SetVideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string, cfg *camera.VideoEncoderConfig) error {
	streamKey := "mainStream"
	if profileID == "sub" {
		streamKey = "subStream"
	}

	params := map[string]any{
		"Enc": map[string]any{
			streamKey: map[string]any{
				"frameRate": cfg.FPS,
				"bitRate":   cfg.BitrateKbps,
				"size": map[string]any{
					"width":  cfg.Resolution.Width,
					"height": cfg.Resolution.Height,
				},
			},
		},
	}

	_, err := doRPC(ctx, addr, creds, "SetEnc", params)
	return err
}

// NetworkConfig retrieves the network configuration.
func (a *Adapter) NetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.NetworkConfig, error) {
	resp, err := doRPC(ctx, addr, creds, "GetNetPort", nil)
	if err != nil {
		return nil, err
	}

	netPort, err := nestedMap(resp, "value", "NetPort")
	if err != nil {
		return nil, fmt.Errorf("reolink: GetNetPort: %w", err)
	}

	return &camera.NetworkConfig{
		HTTPPort: intVal(netPort, "httpPort"),
		RTSPPort: intVal(netPort, "rtspPort"),
	}, nil
}

// SetNetworkConfig updates the network configuration.
func (a *Adapter) SetNetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, cfg *camera.NetworkConfig) error {
	params := map[string]any{
		"NetPort": map[string]any{
			"httpPort": cfg.HTTPPort,
			"rtspPort": cfg.RTSPPort,
		},
	}
	_, err := doRPC(ctx, addr, creds, "SetNetPort", params)
	return err
}

// ImagingSettings retrieves the imaging settings.
func (a *Adapter) ImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.ImagingSettings, error) {
	resp, err := doRPC(ctx, addr, creds, "GetImage", map[string]any{"channel": 0})
	if err != nil {
		return nil, err
	}

	img, err := nestedMap(resp, "value", "Image")
	if err != nil {
		return nil, fmt.Errorf("reolink: GetImage: %w", err)
	}

	return &camera.ImagingSettings{
		Brightness: floatVal(img, "bright"),
		Contrast:   floatVal(img, "contrast"),
		Saturation: floatVal(img, "saturation"),
		Sharpness:  floatVal(img, "sharpen"),
	}, nil
}

// SetImagingSettings updates the imaging settings.
func (a *Adapter) SetImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials, settings *camera.ImagingSettings) error {
	params := map[string]any{
		"Image": map[string]any{
			"bright":     int(settings.Brightness),
			"contrast":   int(settings.Contrast),
			"saturation": int(settings.Saturation),
			"sharpen":    int(settings.Sharpness),
		},
		"channel": 0,
	}
	_, err := doRPC(ctx, addr, creds, "SetImage", params)
	return err
}

// ContinuousMove starts continuous PTZ movement.
func (a *Adapter) ContinuousMove(ctx context.Context, addr string, creds camera.DeviceCredentials, pan, tilt, zoom float64) error {
	op := "Right"
	if pan < 0 {
		op = "Left"
	}
	if tilt > 0 {
		op = "Up"
	}
	if tilt < 0 {
		op = "Down"
	}
	if zoom > 0 {
		op = "ZoomInc"
	}
	if zoom < 0 {
		op = "ZoomDec"
	}

	speed := int(absFloat(pan)*64 + absFloat(tilt)*64 + absFloat(zoom)*64)
	if speed == 0 {
		speed = 1
	}

	params := map[string]any{"channel": 0, "op": op, "speed": speed}
	_, err := doRPC(ctx, addr, creds, "PtzCtrl", params)
	return err
}

// StopPTZ stops PTZ movement.
func (a *Adapter) StopPTZ(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	params := map[string]any{"channel": 0, "op": "Stop"}
	_, err := doRPC(ctx, addr, creds, "PtzCtrl", params)
	return err
}

// ListPresets returns available PTZ presets.
func (a *Adapter) ListPresets(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.PTZPreset, error) {
	resp, err := doRPC(ctx, addr, creds, "GetPtzPreset", map[string]any{"channel": 0})
	if err != nil {
		return nil, err
	}

	val, ok := resp["value"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("reolink: GetPtzPreset: missing value field")
	}
	presetList, ok := val["PtzPreset"].([]any)
	if !ok {
		return nil, nil
	}

	var presets []camera.PTZPreset
	for _, p := range presetList {
		pm, ok := p.(map[string]any)
		if !ok {
			continue
		}
		presets = append(presets, camera.PTZPreset{
			ID:   fmt.Sprintf("%v", pm["id"]),
			Name: strVal(pm, "name"),
		})
	}
	return presets, nil
}

// GotoPreset moves the camera to a preset position.
func (a *Adapter) GotoPreset(ctx context.Context, addr string, creds camera.DeviceCredentials, presetID string) error {
	params := map[string]any{"channel": 0, "op": "ToPos", "id": presetID}
	_, err := doRPC(ctx, addr, creds, "PtzCtrl", params)
	return err
}

// SystemTime retrieves the device system time.
func (a *Adapter) SystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials) (time.Time, error) {
	resp, err := doRPC(ctx, addr, creds, "GetTime", nil)
	if err != nil {
		return time.Time{}, err
	}

	t, err := nestedMap(resp, "value", "Time")
	if err != nil {
		return time.Time{}, fmt.Errorf("reolink: GetTime: %w", err)
	}

	return time.Date(
		intVal(t, "year"), time.Month(intVal(t, "mon")), intVal(t, "day"),
		intVal(t, "hour"), intVal(t, "min"), intVal(t, "sec"),
		0, time.UTC), nil
}

// SetSystemTime updates the device system time.
func (a *Adapter) SetSystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials, t time.Time) error {
	params := map[string]any{
		"Time": map[string]any{
			"year": t.Year(), "mon": int(t.Month()), "day": t.Day(),
			"hour": t.Hour(), "min": t.Minute(), "sec": t.Second(),
		},
	}
	_, err := doRPC(ctx, addr, creds, "SetTime", params)
	return err
}

// Reboot restarts the device.
func (a *Adapter) Reboot(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	_, err := doRPC(ctx, addr, creds, "Reboot", nil)
	return err
}

func doRPC(ctx context.Context, addr string, creds camera.DeviceCredentials, cmd string, params map[string]any) (map[string]any, error) {
	token, err := login(ctx, addr, creds)
	if err != nil {
		return nil, err
	}

	reqBody := []map[string]any{{"cmd": cmd, "action": 0}}
	if params != nil {
		reqBody[0]["param"] = params
	}

	data, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("http://%s/cgi-bin/api.cgi?cmd=%s&token=%s", addr, cmd, token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	respData, err := httpx.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reolink: %w", err)
	}

	var result []map[string]any
	if err := json.Unmarshal(respData, &result); err != nil {
		return nil, fmt.Errorf("reolink: decode %s response: %w", cmd, err)
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("empty response from %s", cmd)
	}

	return result[0], nil
}

func login(ctx context.Context, addr string, creds camera.DeviceCredentials) (string, error) {
	loginBody := []map[string]any{{
		"cmd":    "Login",
		"action": 0,
		"param": map[string]any{
			"User": map[string]any{
				"userName": creds.Username,
				"password": creds.Password,
			},
		},
	}}

	data, err := json.Marshal(loginBody)
	if err != nil {
		return "", fmt.Errorf("reolink: encode login body: %w", err)
	}
	url := fmt.Sprintf("http://%s/cgi-bin/api.cgi?cmd=Login", addr)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	respData, err := httpx.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reolink: login: %w", err)
	}
	var result []map[string]any
	if err := json.Unmarshal(respData, &result); err != nil {
		return "", fmt.Errorf("reolink: decode login response: %w", err)
	}

	if len(result) == 0 {
		return "", fmt.Errorf("login failed: empty response")
	}

	val, ok := result[0]["value"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("login failed: no value in response")
	}
	token, ok := val["Token"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("login failed: no token")
	}
	return strVal(token, "name"), nil
}

// nestedMap walks a chain of map[string]any keys, returning a typed error if
// any step is missing or not a nested object. It replaces the previous
// panic-on-mismatch `.(map[string]any)` casts that crashed the process on
// unexpected Reolink response shapes.
func nestedMap(m map[string]any, path ...string) (map[string]any, error) {
	current := m
	for _, key := range path {
		next, ok := current[key].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("missing or non-object field %q", key)
		}
		current = next
	}
	return current, nil
}

func strVal(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		return fmt.Sprintf("%v", v)
	}
	return ""
}

func intVal(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}

func floatVal(m map[string]any, key string) float64 {
	if v, ok := m[key].(float64); ok {
		return v
	}
	return 0
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

var _ camera.DeviceAdapter = (*Adapter)(nil)
