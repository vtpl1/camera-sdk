package discovery

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
)

// PortScanProber discovers cameras by scanning common camera ports.
type PortScanProber struct {
	log camera.Logger
}

// NewPortScanProber creates a TCP port scan prober.
func NewPortScanProber(log camera.Logger) *PortScanProber {
	return &PortScanProber{log: log}
}

// Method returns the discovery method identifier.
func (p *PortScanProber) Method() camera.DiscoveryMethod { return camera.DiscoveryPortScan }

// portScanState holds shared mutable state for a port scan run.
// It deliberately does not hold a context or results channel: both are passed
// as arguments to recordAndEmit so context lifetime is not tied to the struct.
type portScanState struct {
	mu      sync.Mutex
	ipPorts map[string][]int
	emitted map[string]bool
}

// recordAndEmit appends port to the IP's record and, if this is the first
// observation of that IP, builds and emits a device snapshot. The channel
// send happens outside the lock so a slow consumer cannot block other probers.
func (s *portScanState) recordAndEmit(ctx context.Context, results chan<- *camera.DiscoveredDevice, ipStr string, port int) {
	s.mu.Lock()
	s.ipPorts[ipStr] = append(s.ipPorts[ipStr], port)
	firstTime := !s.emitted[ipStr]
	if firstTime {
		s.emitted[ipStr] = true
	}
	portsSnapshot := append([]int(nil), s.ipPorts[ipStr]...)
	s.mu.Unlock()

	if firstTime {
		emitDevice(ctx, results, ipStr, portsSnapshot)
	}
}

// emitDevice builds a DiscoveredDevice from the given open ports and sends it
// on results, abandoning the send if ctx is canceled. openPorts must already
// be a caller-owned copy — emitDevice stores it directly in the device struct.
func emitDevice(ctx context.Context, results chan<- *camera.DiscoveredDevice, ipStr string, openPorts []int) {
	dev := &camera.DiscoveredDevice{
		IPAddress:    ipStr,
		Methods:      []camera.DiscoveryMethod{camera.DiscoveryPortScan},
		OpenPorts:    openPorts,
		DiscoveredAt: time.Now().UTC(),
	}
	classifyPorts(dev, openPorts)
	select {
	case results <- dev:
	case <-ctx.Done():
	}
}

func classifyPorts(dev *camera.DiscoveredDevice, ports []int) {
	for _, port := range ports {
		switch port {
		case 554, 8554:
			dev.RTSPPorts = append(dev.RTSPPorts, port)
		case 80, 443, 8080, 8899:
			dev.HTTPPorts = append(dev.HTTPPorts, port)
		case 37777:
			dev.Vendor = "dahua"
			dev.VendorSource = "port_37777"
			dev.VendorConfidence = camera.VendorConfidenceLow
		case 8000:
			dev.Vendor = "hikvision"
			dev.VendorSource = "port_8000"
			dev.VendorConfidence = camera.VendorConfidenceLow
		case 34567:
			dev.Vendor = "xmeye"
			dev.VendorSource = "port_34567"
			dev.VendorConfidence = camera.VendorConfidenceLow
		}
	}
}

// Probe runs a TCP port scan on the configured subnet.
func (p *PortScanProber) Probe(ctx context.Context, cfg *camera.DiscoveryConfig, results chan<- *camera.DiscoveredDevice) {
	ips, err := camera.ParseSubnetIPs(cfg.Subnet)
	if err != nil {
		p.log.WithError(err).Errorf("failed to parse subnet %s", cfg.Subnet)
		return
	}

	ports := cfg.ScanPorts
	if len(ports) == 0 {
		ports = camera.DefaultScanPorts()
	}

	maxConcurrent := cfg.MaxConcurrentScans
	if maxConcurrent <= 0 {
		maxConcurrent = 50
	}

	state := &portScanState{
		ipPorts: make(map[string][]int),
		emitted: make(map[string]bool),
	}
	sem := make(chan struct{}, maxConcurrent)

	var wg sync.WaitGroup
	for _, ip := range ips {
		for _, port := range ports {
			if !acquireSem(ctx, sem, &wg) {
				wg.Wait()
				return
			}
			go func(ipStr string, port int) {
				defer wg.Done()
				defer func() { <-sem }()

				conn, dialErr := (&net.Dialer{Timeout: cfg.ProbeTimeout}).DialContext(ctx, "tcp", net.JoinHostPort(ipStr, strconv.Itoa(port)))
				if dialErr != nil {
					return
				}
				_ = conn.Close()
				state.recordAndEmit(ctx, results, ipStr, port)
			}(ip.String(), port)
		}
	}

	wg.Wait()

	// Re-emit IPs that found additional ports after the initial emit.
	// Snapshot under the lock first so the subsequent channel sends do not
	// run while holding the mutex.
	state.mu.Lock()
	reemit := make(map[string][]int, len(state.ipPorts))
	for ipStr, openPorts := range state.ipPorts {
		if len(openPorts) > 1 {
			reemit[ipStr] = append([]int(nil), openPorts...)
		}
	}
	state.mu.Unlock()

	for ipStr, openPorts := range reemit {
		if ctx.Err() != nil {
			return
		}
		emitDevice(ctx, results, ipStr, openPorts)
	}

	p.log.Infof("port scan complete: scanned %d hosts x %d ports", len(ips), len(ports))
}

// acquireSem adds to the WaitGroup and acquires the semaphore, respecting ctx.
// Returns false if ctx was canceled (the caller should stop dispatching).
func acquireSem(ctx context.Context, sem chan struct{}, wg *sync.WaitGroup) bool {
	select {
	case <-ctx.Done():
		return false
	default:
	}

	wg.Add(1)
	select {
	case sem <- struct{}{}:
		return true
	case <-ctx.Done():
		wg.Done()
		return false
	}
}
