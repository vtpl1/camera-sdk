package discovery

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
)

// RTSPProber discovers cameras by sending RTSP OPTIONS requests.
type RTSPProber struct {
	log camera.Logger
}

// NewRTSPProber creates an RTSP prober.
func NewRTSPProber(log camera.Logger) *RTSPProber {
	return &RTSPProber{log: log}
}

// Method returns the discovery method identifier.
func (p *RTSPProber) Method() camera.DiscoveryMethod { return camera.DiscoveryRTSP }

// Probe tests RTSP connectivity on discovered devices.
func (p *RTSPProber) Probe(ctx context.Context, cfg *camera.DiscoveryConfig, results chan<- *camera.DiscoveredDevice) {
	ips, err := camera.ParseSubnetIPs(cfg.Subnet)
	if err != nil {
		p.log.WithError(err).Errorf("failed to parse subnet %s", cfg.Subnet)
		return
	}

	rtspPorts := []int{554, 8554}
	maxConcurrent := cfg.MaxConcurrentScans
	if maxConcurrent <= 0 {
		maxConcurrent = 50
	}

	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup

	for _, ip := range ips {
		for _, port := range rtspPorts {
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			default:
			}

			wg.Add(1)
			// Use select so semaphore acquire respects cancellation.
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				wg.Done()
				wg.Wait()
				return
			}
			go func(ipStr string, port int) {
				defer wg.Done()
				defer func() { <-sem }()

				dev := p.probeRTSP(ctx, ipStr, port, cfg.ProbeTimeout)
				if dev != nil {
					select {
					case results <- dev:
					case <-ctx.Done():
					}
				}
			}(ip.String(), port)
		}
	}

	wg.Wait()
}

func (p *RTSPProber) probeRTSP(ctx context.Context, ip string, port int, timeout time.Duration) *camera.DiscoveredDevice {
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	conn, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(timeout))

	options := fmt.Sprintf("OPTIONS rtsp://%s:%d/ RTSP/1.0\r\nCSeq: 1\r\n\r\n", ip, port)
	if _, writeErr := conn.Write([]byte(options)); writeErr != nil {
		return nil
	}

	buf := make([]byte, 2048)
	n, err := conn.Read(buf)
	if err != nil {
		return nil
	}

	response := string(buf[:n])
	if !strings.Contains(response, "RTSP/1.0") {
		return nil
	}

	dev := &camera.DiscoveredDevice{
		IPAddress:    ip,
		Methods:      []camera.DiscoveryMethod{camera.DiscoveryRTSP},
		RTSPPorts:    []int{port},
		DiscoveredAt: time.Now().UTC(),
	}

	headers := parseHTTPHeaders(response)
	if server, ok := headers["server"]; ok {
		dev.RTSPServer = server
		dev.Vendor = camera.NormalizeVendor(server)
		if dev.Vendor != "" {
			dev.VendorSource = "rtsp_server"
			dev.VendorConfidence = camera.VendorConfidenceMedium
		}
	}

	return dev
}
