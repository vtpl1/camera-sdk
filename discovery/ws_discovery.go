package discovery

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
)

// WSDiscoveryProber discovers ONVIF cameras via WS-Discovery SOAP multicast.
type WSDiscoveryProber struct {
	log camera.Logger
}

// NewWSDiscoveryProber creates a WS-Discovery prober.
func NewWSDiscoveryProber(log camera.Logger) *WSDiscoveryProber {
	return &WSDiscoveryProber{log: log}
}

// Method returns the discovery method identifier.
func (p *WSDiscoveryProber) Method() camera.DiscoveryMethod { return camera.DiscoveryWS }

// Probe runs WS-Discovery on the configured subnet.
func (p *WSDiscoveryProber) Probe(ctx context.Context, cfg *camera.DiscoveryConfig, results chan<- *camera.DiscoveredDevice) {
	multicastAddr := "239.255.255.250:3702"

	conn, err := new(net.ListenConfig).ListenPacket(ctx, "udp4", ":0")
	if err != nil {
		p.log.WithError(err).Error("failed to create UDP socket for WS-Discovery")
		return
	}
	defer func() { _ = conn.Close() }()

	dst, err := net.ResolveUDPAddr("udp4", multicastAddr)
	if err != nil {
		p.log.WithError(err).Error("failed to resolve WS-Discovery multicast address")
		return
	}

	probe := wsDiscoveryProbeMessage()
	if _, err := conn.WriteTo(probe, dst); err != nil {
		p.log.WithError(err).Error("failed to send WS-Discovery probe")
		return
	}

	p.log.Info("WS-Discovery probe sent to 239.255.255.250:3702")

	deadline := time.Now().Add(max(cfg.ProbeTimeout, 3*time.Second))
	_ = conn.SetReadDeadline(deadline)

	buf := make([]byte, 8192)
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

		dev := parseWSDiscoveryResponse(buf[:n], addr.(*net.UDPAddr).IP.String())
		if dev != nil {
			select {
			case results <- dev:
			case <-ctx.Done():
				return
			}
		}
	}
}

func wsDiscoveryProbeMessage() []byte {
	msg := `<?xml version="1.0" encoding="UTF-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
            xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing"
            xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"
            xmlns:dn="http://www.onvif.org/ver10/network/wsdl">
  <s:Header>
    <a:Action s:mustUnderstand="1">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</a:Action>
    <a:MessageID>urn:uuid:` + fmt.Sprintf("%d", time.Now().UnixNano()) + `</a:MessageID>
    <a:ReplyTo><a:Address>http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</a:Address></a:ReplyTo>
    <a:To s:mustUnderstand="1">urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To>
  </s:Header>
  <s:Body>
    <d:Probe>
      <d:Types>dn:NetworkVideoTransmitter</d:Types>
    </d:Probe>
  </s:Body>
</s:Envelope>`
	return []byte(msg)
}

func parseWSDiscoveryResponse(data []byte, ip string) *camera.DiscoveredDevice {
	body := string(data)

	dev := &camera.DiscoveredDevice{
		IPAddress:    ip,
		Methods:      []camera.DiscoveryMethod{camera.DiscoveryWS},
		DiscoveredAt: time.Now().UTC(),
	}

	parseXAddrs(body, dev)
	parseScopes(body, dev)

	return dev
}

func parseXAddrs(body string, dev *camera.DiscoveredDevice) {
	idx := strings.Index(body, "<d:XAddrs>")
	if idx < 0 {
		return
	}
	end := strings.Index(body[idx:], "</d:XAddrs>")
	if end < 0 {
		return
	}

	xaddrs := body[idx+10 : idx+end]
	dev.ONVIFEndpoint = strings.TrimSpace(strings.Split(xaddrs, " ")[0])

	if !strings.Contains(dev.ONVIFEndpoint, ":") {
		return
	}
	parts := strings.Split(dev.ONVIFEndpoint, ":")
	if len(parts) >= 3 {
		portStr := strings.Split(parts[2], "/")[0]
		var port int
		if n, _ := fmt.Sscanf(portStr, "%d", &port); n == 1 {
			dev.ONVIFPort = port
		}
	}
}

func parseScopes(body string, dev *camera.DiscoveredDevice) {
	idx := strings.Index(body, "<d:Scopes>")
	if idx < 0 {
		return
	}
	end := strings.Index(body[idx:], "</d:Scopes>")
	if end < 0 {
		return
	}

	scopes := strings.TrimSpace(body[idx+10 : idx+end])
	dev.ONVIFScopes = strings.Fields(scopes)

	for _, scope := range dev.ONVIFScopes {
		scopeLower := strings.ToLower(scope)
		if _, after, ok := strings.Cut(scopeLower, "hardware/"); ok {
			dev.Model = after
		}
		if _, after, ok := strings.Cut(scopeLower, "name/"); ok {
			dev.Hostname = after
		}
		if _, after, ok := strings.Cut(scopeLower, "manufacturer/"); ok {
			dev.Manufacturer = after
			vendor := camera.NormalizeVendor(after)
			if vendor != "" {
				dev.Vendor = vendor
				dev.VendorSource = "ws_discovery"
				dev.VendorConfidence = camera.VendorConfidenceHigh
			}
		}
	}
}
