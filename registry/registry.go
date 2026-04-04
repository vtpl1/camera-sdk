// Package registry manages vendor-specific protocol adapters and selects the
// appropriate one based on discovered vendor information.
package registry

import (
	"fmt"

	"github.com/vtpl1/camera-sdk/axis"
	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/dahua"
	"github.com/vtpl1/camera-sdk/hikvision"
	"github.com/vtpl1/camera-sdk/onvif"
	"github.com/vtpl1/camera-sdk/reolink"
	"github.com/vtpl1/camera-sdk/vivotek"
)

// AdapterRegistry manages vendor-specific protocol adapters and selects the
// appropriate one based on discovered vendor information.
type AdapterRegistry struct {
	adapters map[camera.VendorType]camera.DeviceAdapter
	fallback camera.DeviceAdapter
}

// NewAdapterRegistry creates a registry with the provided vendor adapters.
// The first adapter is used as the ONVIF/universal fallback.
func NewAdapterRegistry(adapters ...camera.DeviceAdapter) *AdapterRegistry {
	reg := &AdapterRegistry{
		adapters: make(map[camera.VendorType]camera.DeviceAdapter, len(adapters)),
	}
	for _, a := range adapters {
		reg.adapters[a.Vendor()] = a
		if reg.fallback == nil {
			reg.fallback = a
		}
	}
	return reg
}

// NewDefaultAdapterRegistry creates a registry with all built-in vendor adapters.
func NewDefaultAdapterRegistry() *AdapterRegistry {
	return NewAdapterRegistry(
		onvif.New(),
		hikvision.New(),
		dahua.New(),
		reolink.New(),
		axis.New(),
		vivotek.New(),
	)
}

// Adapter returns the protocol adapter for a given vendor.
// Falls back to ONVIF if the vendor is unknown or not registered.
func (r *AdapterRegistry) Adapter(vendor camera.VendorType) camera.DeviceAdapter {
	if adapter, ok := r.adapters[vendor]; ok {
		return adapter
	}
	return r.fallback
}

// AdapterForDevice selects the best adapter for a discovered device.
func (r *AdapterRegistry) AdapterForDevice(dev *camera.DiscoveredDevice) (camera.DeviceAdapter, error) {
	if dev.Vendor != "" {
		vendor := camera.VendorType(dev.Vendor)
		if adapter, ok := r.adapters[vendor]; ok {
			return adapter, nil
		}
	}

	if dev.ONVIFEndpoint != "" || dev.ONVIFPort > 0 {
		return r.adapters[camera.VendorONVIF], nil
	}

	if len(dev.HTTPPorts) > 0 {
		return r.fallback, nil
	}

	return nil, fmt.Errorf("no suitable adapter for device at %s (vendor=%s)", dev.IPAddress, dev.Vendor)
}

// ListVendors returns all supported vendor types.
func (r *AdapterRegistry) ListVendors() []camera.VendorType {
	vendors := make([]camera.VendorType, 0, len(r.adapters))
	for v := range r.adapters {
		vendors = append(vendors, v)
	}
	return vendors
}

// Count returns the number of registered vendor adapters.
func (r *AdapterRegistry) Count() int {
	return len(r.adapters)
}
