package discovery

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
)

// SSDPProber discovers cameras via UPnP SSDP M-SEARCH multicast.
type SSDPProber struct {
	log camera.Logger
}

// NewSSDPProber creates an SSDP prober.
func NewSSDPProber(log camera.Logger) *SSDPProber {
	return &SSDPProber{log: log}
}

// Method returns the discovery method identifier.
func (p *SSDPProber) Method() camera.DiscoveryMethod { return camera.DiscoverySSDP }

// Probe runs SSDP discovery on the configured subnet.
func (p *SSDPProber) Probe(ctx context.Context, cfg *camera.DiscoveryConfig, results chan<- *camera.DiscoveredDevice) {
	multicastAddr := "239.255.255.250:1900"

	conn, err := new(net.ListenConfig).ListenPacket(ctx, "udp4", ":0")
	if err != nil {
		p.log.WithError(err).Error("failed to create UDP socket for SSDP")
		return
	}
	defer func() { _ = conn.Close() }()

	dst, err := net.ResolveUDPAddr("udp4", multicastAddr)
	if err != nil {
		return
	}

	msearch := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 3\r\n" +
		"ST: ssdp:all\r\n" +
		"\r\n"

	if _, err := conn.WriteTo([]byte(msearch), dst); err != nil {
		p.log.WithError(err).Error("failed to send SSDP M-SEARCH")
		return
	}

	p.log.Info("SSDP M-SEARCH sent to 239.255.255.250:1900")

	deadline := time.Now().Add(max(cfg.ProbeTimeout, 3*time.Second))
	_ = conn.SetReadDeadline(deadline)

	buf := make([]byte, 4096)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			break
		}

		ip := addrIP(addr)
		dev := parseSSDPResponse(buf[:n], ip)
		if dev != nil {
			select {
			case results <- dev:
			case <-ctx.Done():
				return
			}
		}
	}
}

func parseSSDPResponse(data []byte, ip string) *camera.DiscoveredDevice {
	response := string(data)
	headers := parseHTTPHeaders(response)

	server := headers["server"]
	location := headers["location"]

	if !isCameraDevice(server, location) {
		return nil
	}

	dev := &camera.DiscoveredDevice{
		IPAddress:    ip,
		Methods:      []camera.DiscoveryMethod{camera.DiscoverySSDP},
		SSDPServer:   server,
		SSDPLocation: location,
		DiscoveredAt: time.Now().UTC(),
	}

	dev.Vendor = camera.NormalizeVendor(server)
	if dev.Vendor != "" {
		dev.VendorSource = "ssdp_server"
		dev.VendorConfidence = camera.VendorConfidenceMedium
	}

	return dev
}

func isCameraDevice(server, location string) bool {
	combined := strings.ToLower(server + " " + location)
	keywords := []string{
		"camera", "ipc", "nvr", "dvr", "video", "onvif",
		"hikvision", "dahua", "axis", "reolink", "amcrest", "vivotek",
	}
	for _, kw := range keywords {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// addrIP returns the IP portion of a net.Addr as a string, using a checked
// type assertion so a future change to the socket type cannot panic.
func addrIP(addr net.Addr) string {
	if udp, ok := addr.(*net.UDPAddr); ok {
		return udp.IP.String()
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}

func parseHTTPHeaders(response string) map[string]string {
	headers := make(map[string]string)
	for line := range strings.SplitSeq(response, "\r\n") {
		if key, val, ok := strings.Cut(line, ":"); ok {
			headers[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(val)
		}
	}
	return headers
}
