package discovery

import (
	"cmp"
	"context"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/registry"
)

// EnrichDevice attempts to fetch additional device info and stream profiles
// from a discovered device using the appropriate vendor adapter.
func EnrichDevice(ctx context.Context, dev *camera.DiscoveredDevice, reg *registry.AdapterRegistry, creds []camera.DiscoveryCredential) {
	adapter, err := reg.AdapterForDevice(dev)
	if err != nil {
		return
	}

	for _, cred := range creds {
		dc := camera.DeviceCredentials(cred)
		info, infoErr := adapter.DeviceInfo(ctx, dev.IPAddress, dc)
		if infoErr != nil {
			continue
		}

		dev.Manufacturer = cmp.Or(dev.Manufacturer, info.Manufacturer)
		dev.Model = cmp.Or(dev.Model, info.Model)
		dev.Firmware = cmp.Or(dev.Firmware, info.Firmware)
		dev.SerialNumber = cmp.Or(dev.SerialNumber, info.SerialNumber)
		dev.HardwareID = cmp.Or(dev.HardwareID, info.HardwareID)
		dev.MACAddress = cmp.Or(dev.MACAddress, info.MACAddress)

		profiles, profileErr := adapter.StreamProfiles(ctx, dev.IPAddress, dc)
		if profileErr == nil {
			dev.Streams = profiles
		}
		break
	}
}
