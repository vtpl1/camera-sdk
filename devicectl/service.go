// Package devicectl provides vendor-agnostic device control operations
// (video encoder, imaging, PTZ, streams, reboot) with automatic credential
// resolution and caching.
package devicectl

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/registry"
)

// DeviceResolver provides the device address and vendor information needed
// to select an adapter and connect.
type DeviceResolver interface {
	ResolveDevice(ctx context.Context, deviceID uuid.UUID) (*DeviceTarget, error)
}

// DeviceTarget holds the information needed to contact a device.
type DeviceTarget struct {
	ID           uuid.UUID
	Address      string
	Manufacturer string
	Credentials  []camera.DeviceCredentials
}

// Service provides vendor-agnostic device control operations.
type Service struct {
	registry *registry.AdapterRegistry
	resolver DeviceResolver
	log      camera.Logger

	credMu     sync.RWMutex
	knownCreds map[uuid.UUID]camera.DeviceCredentials
}

// NewService creates a device control service.
func NewService(reg *registry.AdapterRegistry, resolver DeviceResolver, log camera.Logger) *Service {
	return &Service{
		registry:   reg,
		resolver:   resolver,
		log:        log,
		knownCreds: make(map[uuid.UUID]camera.DeviceCredentials),
	}
}

// Streams returns available stream profiles for a device.
func (s *Service) Streams(ctx context.Context, deviceID uuid.UUID) ([]camera.StreamProfile, error) {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return adapter.StreamProfiles(ctx, target.Address, creds)
}

// VideoEncoder returns the video encoder config for a device and profile.
func (s *Service) VideoEncoder(ctx context.Context, deviceID uuid.UUID, profileID string) (*camera.VideoEncoderConfig, error) {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return adapter.VideoEncoderConfig(ctx, target.Address, creds, profileID)
}

// SetVideoEncoder applies a video encoder configuration.
func (s *Service) SetVideoEncoder(ctx context.Context, deviceID uuid.UUID, profileID string, cfg *camera.VideoEncoderConfig) error {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return err
	}
	return adapter.SetVideoEncoderConfig(ctx, target.Address, creds, profileID, cfg)
}

// Imaging returns the imaging settings for a device.
func (s *Service) Imaging(ctx context.Context, deviceID uuid.UUID) (*camera.ImagingSettings, error) {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return adapter.ImagingSettings(ctx, target.Address, creds)
}

// SetImaging applies imaging settings.
func (s *Service) SetImaging(ctx context.Context, deviceID uuid.UUID, settings *camera.ImagingSettings) error {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return err
	}
	return adapter.SetImagingSettings(ctx, target.Address, creds, settings)
}

// PTZMove starts continuous PTZ movement.
func (s *Service) PTZMove(ctx context.Context, deviceID uuid.UUID, pan, tilt, zoom float64) error {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return err
	}
	return adapter.ContinuousMove(ctx, target.Address, creds, pan, tilt, zoom)
}

// PTZStop stops PTZ movement.
func (s *Service) PTZStop(ctx context.Context, deviceID uuid.UUID) error {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return err
	}
	return adapter.StopPTZ(ctx, target.Address, creds)
}

// PTZPresets returns all PTZ presets.
func (s *Service) PTZPresets(ctx context.Context, deviceID uuid.UUID) ([]camera.PTZPreset, error) {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return adapter.ListPresets(ctx, target.Address, creds)
}

// PTZGotoPreset moves to a preset position.
func (s *Service) PTZGotoPreset(ctx context.Context, deviceID uuid.UUID, presetID string) error {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return err
	}
	return adapter.GotoPreset(ctx, target.Address, creds, presetID)
}

// Reboot initiates a device reboot.
func (s *Service) Reboot(ctx context.Context, deviceID uuid.UUID) error {
	adapter, target, creds, err := s.resolveAdapter(ctx, deviceID)
	if err != nil {
		return err
	}
	return adapter.Reboot(ctx, target.Address, creds)
}

// ClearCredentials removes cached credentials for a device.
func (s *Service) ClearCredentials(deviceID uuid.UUID) {
	s.credMu.Lock()
	delete(s.knownCreds, deviceID)
	s.credMu.Unlock()
}

func (s *Service) resolveAdapter(ctx context.Context, deviceID uuid.UUID) (camera.DeviceAdapter, *DeviceTarget, camera.DeviceCredentials, error) {
	target, err := s.resolver.ResolveDevice(ctx, deviceID)
	if err != nil {
		return nil, nil, camera.DeviceCredentials{}, fmt.Errorf("device %s not found: %w", deviceID, err)
	}

	vendor := camera.ResolveVendor(target.Manufacturer)
	adapter := s.registry.Adapter(vendor)

	s.credMu.RLock()
	if cached, ok := s.knownCreds[deviceID]; ok {
		s.credMu.RUnlock()
		return adapter, target, cached, nil
	}
	credList := make([]camera.DeviceCredentials, len(target.Credentials))
	copy(credList, target.Credentials)
	s.credMu.RUnlock()

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var lastErr error
	for _, cred := range credList {
		_, err := adapter.DeviceInfo(probeCtx, target.Address, cred)
		if err == nil {
			s.credMu.Lock()
			s.knownCreds[deviceID] = cred
			s.credMu.Unlock()
			s.log.Infof("devicectl: credentials resolved for %s — user=%s", target.Address, cred.Username)
			return adapter, target, cred, nil
		}
		lastErr = err
	}

	if lastErr != nil {
		return nil, nil, camera.DeviceCredentials{}, fmt.Errorf("no credentials worked for %s: %w", target.Address, lastErr)
	}
	if len(credList) == 0 {
		return nil, nil, camera.DeviceCredentials{}, fmt.Errorf("no credentials configured for %s", target.Address)
	}
	return adapter, target, credList[0], nil
}
