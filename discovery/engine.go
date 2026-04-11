// Package discovery implements network camera discovery using ONVIF, SSDP, port scan, and RTSP probing.
package discovery

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/vtpl1/camera-sdk/camera"
)

// Engine runs parallel camera discovery using multiple methods and merges results by IP.
type Engine struct {
	log     camera.Logger
	probers []Prober
}

// Prober is the interface each discovery method implements.
//
// Implementations must not panic: the engine recovers panics in its own
// forwarding goroutines and logs them, but a panic inside Probe still
// prevents that prober from completing its scan. Treat any programmer error
// the same as any other error and return cleanly.
type Prober interface {
	// Method returns the discovery method identifier.
	Method() camera.DiscoveryMethod

	// Probe discovers devices on the network. Results are sent on the channel.
	// The prober must close the channel when done.
	Probe(ctx context.Context, cfg *camera.DiscoveryConfig, results chan<- *camera.DiscoveredDevice)
}

// NewEngine creates a discovery engine. If no probers are provided, all four
// default probers are registered.
func NewEngine(log camera.Logger, probers ...Prober) *Engine {
	if len(probers) == 0 {
		probers = []Prober{
			NewWSDiscoveryProber(log.WithField("prober", "ws-discovery")),
			NewSSDPProber(log.WithField("prober", "ssdp")),
			NewPortScanProber(log.WithField("prober", "port-scan")),
			NewRTSPProber(log.WithField("prober", "rtsp")),
		}
	}
	return &Engine{log: log, probers: probers}
}

// DiscoverStream runs all enabled discovery methods in parallel and streams
// merged devices on the returned channel as they are found.
func (e *Engine) DiscoverStream(ctx context.Context, cfg *camera.DiscoveryConfig) <-chan *camera.DiscoveredDevice {
	if cfg == nil {
		cfg = camera.DefaultDiscoveryConfig("192.168.1.0/24")
	}

	out := make(chan *camera.DiscoveredDevice, 64)

	go func() {
		defer close(out)

		rawResults := e.runProbers(ctx, cfg)

		merged := make(map[string]*camera.DiscoveredDevice)
		for dev := range rawResults {
			existing, ok := merged[dev.IPAddress]
			if !ok {
				merged[dev.IPAddress] = dev
				e.emitIfValid(ctx, dev, cfg, out)
				continue
			}
			mergeDevice(existing, dev)
			e.emitIfValid(ctx, existing, cfg, out)
		}

		e.log.Infof("discovery complete: %d devices found on %s", len(merged), cfg.Subnet)
	}()

	return out
}

// emitIfValid sends a device to the output channel if it passes exclusion filters.
func (e *Engine) emitIfValid(ctx context.Context, dev *camera.DiscoveredDevice, cfg *camera.DiscoveryConfig, out chan<- *camera.DiscoveredDevice) {
	if e.shouldExclude(dev, cfg) {
		return
	}
	e.postProcess(dev)
	select {
	case out <- dev:
	case <-ctx.Done():
	}
}

// runProbers starts all enabled probers in parallel and returns a channel of raw results.
func (e *Engine) runProbers(ctx context.Context, cfg *camera.DiscoveryConfig) <-chan *camera.DiscoveredDevice {
	rawResults := make(chan *camera.DiscoveredDevice, 256)
	var wg sync.WaitGroup

	for _, p := range e.probers {
		if !e.isMethodEnabled(p.Method(), cfg) {
			continue
		}
		method := p.Method()
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					e.log.Errorf("discovery: forwarder for %s panicked: %v", method, r)
				}
			}()
			probeCh := make(chan *camera.DiscoveredDevice, 64)
			go func() {
				defer close(probeCh)
				defer func() {
					if r := recover(); r != nil {
						e.log.Errorf("discovery: prober %s panicked: %v", method, r)
					}
				}()
				p.Probe(ctx, cfg, probeCh)
			}()
			// Forward results to rawResults. On context cancel, drain probeCh
			// so the prober goroutine is never blocked on a send.
			for dev := range probeCh {
				select {
				case rawResults <- dev:
				case <-ctx.Done():
					// Drain remaining items so the prober goroutine can finish.
					//nolint:revive // empty-block: intentional drain
					for range probeCh {
					}
					return
				}
			}
		})
	}

	go func() {
		wg.Wait()
		close(rawResults)
	}()

	return rawResults
}

// Discover runs all enabled discovery methods, merges results by IP, and returns
// filtered devices.
func (e *Engine) Discover(ctx context.Context, cfg *camera.DiscoveryConfig) ([]*camera.DiscoveredDevice, error) {
	if cfg == nil {
		cfg = camera.DefaultDiscoveryConfig("192.168.1.0/24")
	}

	rawResults := e.runProbers(ctx, cfg)

	merged := make(map[string]*camera.DiscoveredDevice)
	for dev := range rawResults {
		existing, ok := merged[dev.IPAddress]
		if !ok {
			merged[dev.IPAddress] = dev
			continue
		}
		mergeDevice(existing, dev)
	}

	var devices []*camera.DiscoveredDevice
	for _, dev := range merged {
		if e.shouldExclude(dev, cfg) {
			continue
		}
		if isExcludedRTSPServer(dev.RTSPServer, cfg.ExcludeRTSPServers) {
			dev.RTSPServer = ""
		}
		e.postProcess(dev)
		devices = append(devices, dev)
	}

	e.log.Infof("discovery complete: %d devices found on %s", len(devices), cfg.Subnet)
	return devices, nil
}

func (e *Engine) shouldExclude(dev *camera.DiscoveredDevice, cfg *camera.DiscoveryConfig) bool {
	if isExcludedModel(dev.Model, cfg.ExcludeModels) {
		return true
	}
	if isExcludedRTSPServer(dev.RTSPServer, cfg.ExcludeRTSPServers) && !hasNonRTSPDiscovery(dev) {
		return true
	}
	return false
}

func (e *Engine) postProcess(dev *camera.DiscoveredDevice) {
	if dev.MACAddress != "" {
		macVendor := camera.LookupMACVendor(dev.MACAddress)
		if macVendor != "" && camera.VendorConfidenceMedium > dev.VendorConfidence {
			dev.Vendor = macVendor
			dev.VendorSource = "mac_oui"
			dev.VendorConfidence = camera.VendorConfidenceMedium
		}
	}
	if dev.Manufacturer != "" {
		mfgVendor := camera.NormalizeVendor(dev.Manufacturer)
		if mfgVendor != "" && camera.VendorConfidenceHigh > dev.VendorConfidence {
			dev.Vendor = mfgVendor
			dev.VendorSource = "device_info"
			dev.VendorConfidence = camera.VendorConfidenceHigh
		}
	}
}

func (e *Engine) isMethodEnabled(method camera.DiscoveryMethod, cfg *camera.DiscoveryConfig) bool {
	switch method {
	case camera.DiscoveryWS:
		return cfg.EnableWSDiscovery
	case camera.DiscoverySSDP:
		return cfg.EnableSSDP
	case camera.DiscoveryPortScan:
		return cfg.EnablePortScan
	case camera.DiscoveryRTSP:
		return cfg.EnableRTSPProbe
	case camera.DiscoveryManual:
		return false
	}
	return false
}

func mergeDevice(dst, src *camera.DiscoveredDevice) {
	for _, m := range src.Methods {
		if !containsMethod(dst.Methods, m) {
			dst.Methods = append(dst.Methods, m)
		}
	}

	dst.OpenPorts = mergeInts(dst.OpenPorts, src.OpenPorts)
	dst.RTSPPorts = mergeInts(dst.RTSPPorts, src.RTSPPorts)
	dst.HTTPPorts = mergeInts(dst.HTTPPorts, src.HTTPPorts)

	if dst.MACAddress == "" {
		dst.MACAddress = src.MACAddress
	}
	if dst.Hostname == "" {
		dst.Hostname = src.Hostname
	}
	if dst.Manufacturer == "" {
		dst.Manufacturer = src.Manufacturer
	}
	if dst.Model == "" {
		dst.Model = src.Model
	}
	if dst.Firmware == "" {
		dst.Firmware = src.Firmware
	}
	if dst.SerialNumber == "" {
		dst.SerialNumber = src.SerialNumber
	}
	if dst.HardwareID == "" {
		dst.HardwareID = src.HardwareID
	}
	if src.Vendor != "" && src.VendorConfidence > dst.VendorConfidence {
		dst.Vendor = src.Vendor
		dst.VendorSource = src.VendorSource
		dst.VendorConfidence = src.VendorConfidence
	} else if dst.Vendor == "" {
		dst.Vendor = src.Vendor
		dst.VendorSource = src.VendorSource
		dst.VendorConfidence = src.VendorConfidence
	}
	if dst.ONVIFEndpoint == "" {
		dst.ONVIFEndpoint = src.ONVIFEndpoint
	}
	if dst.ONVIFPort == 0 {
		dst.ONVIFPort = src.ONVIFPort
	}
	if dst.SSDPServer == "" {
		dst.SSDPServer = src.SSDPServer
	}
	if dst.SSDPLocation == "" {
		dst.SSDPLocation = src.SSDPLocation
	}
	if dst.RTSPServer == "" {
		dst.RTSPServer = src.RTSPServer
	}
	for _, s := range src.ONVIFScopes {
		if !containsString(dst.ONVIFScopes, s) {
			dst.ONVIFScopes = append(dst.ONVIFScopes, s)
		}
	}
	if len(dst.Streams) == 0 && len(src.Streams) > 0 {
		dst.Streams = src.Streams
	}
	if dst.HTTPHeaders == nil && src.HTTPHeaders != nil {
		dst.HTTPHeaders = src.HTTPHeaders
	}
}

func containsMethod(methods []camera.DiscoveryMethod, m camera.DiscoveryMethod) bool {
	return slices.Contains(methods, m)
}

func containsString(slice []string, s string) bool {
	return slices.Contains(slice, s)
}

func isExcludedRTSPServer(server string, excludes []string) bool {
	if server == "" || len(excludes) == 0 {
		return false
	}
	lower := strings.ToLower(server)
	for _, ex := range excludes {
		if strings.Contains(lower, strings.ToLower(ex)) {
			return true
		}
	}
	return false
}

func hasNonRTSPDiscovery(dev *camera.DiscoveredDevice) bool {
	for _, m := range dev.Methods {
		if m == camera.DiscoveryWS || m == camera.DiscoverySSDP {
			return true
		}
	}
	for _, p := range dev.OpenPorts {
		switch p {
		case 554, 80, 443, 37777, 8000:
			return true
		}
	}
	return false
}

func isExcludedModel(model string, excludes []string) bool {
	if model == "" || len(excludes) == 0 {
		return false
	}
	lower := strings.ToLower(model)
	for _, ex := range excludes {
		if strings.Contains(lower, strings.ToLower(ex)) {
			return true
		}
	}
	return false
}

func mergeInts(a, b []int) []int {
	seen := make(map[int]bool, len(a))
	for _, v := range a {
		seen[v] = true
	}
	result := append([]int{}, a...)
	for _, v := range b {
		if !seen[v] {
			result = append(result, v)
		}
	}
	return result
}
