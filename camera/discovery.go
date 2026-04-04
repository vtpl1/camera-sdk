package camera

import (
	"net"
	"time"
)

// VendorConfidence indicates how reliable a vendor identification is.
type VendorConfidence int

const (
	VendorConfidenceNone   VendorConfidence = 0 // no vendor identified
	VendorConfidenceLow    VendorConfidence = 1 // port-based guess
	VendorConfidenceMedium VendorConfidence = 2 // MAC OUI, RTSP/SSDP header
	VendorConfidenceHigh   VendorConfidence = 3 // ONVIF scopes, device info, manual
)

// DiscoveryMethod identifies how a camera was discovered.
type DiscoveryMethod string

const (
	DiscoveryWS       DiscoveryMethod = "ws_discovery"
	DiscoverySSDP     DiscoveryMethod = "ssdp"
	DiscoveryPortScan DiscoveryMethod = "port_scan"
	DiscoveryRTSP     DiscoveryMethod = "rtsp_probe"
	DiscoveryManual   DiscoveryMethod = "manual"
)

// DiscoveredDevice represents a camera found during network discovery.
type DiscoveredDevice struct {
	IPAddress    string `json:"ip_address"`
	MACAddress   string `json:"mac_address,omitempty"`
	Hostname     string `json:"hostname,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Firmware     string `json:"firmware,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	HardwareID   string `json:"hardware_id,omitempty"`

	Vendor           string           `json:"vendor"`
	VendorSource     string           `json:"vendor_source"`
	VendorConfidence VendorConfidence `json:"vendor_confidence"`

	Methods   []DiscoveryMethod `json:"methods"`
	OpenPorts []int             `json:"open_ports,omitempty"`
	ONVIFPort int               `json:"onvif_port,omitempty"`
	RTSPPorts []int             `json:"rtsp_ports,omitempty"`
	HTTPPorts []int             `json:"http_ports,omitempty"`

	ONVIFEndpoint string         `json:"onvif_endpoint,omitempty"`
	ONVIFScopes   []string       `json:"onvif_scopes,omitempty"`
	ONVIFProfiles []ONVIFProfile `json:"onvif_profiles,omitempty"`

	SSDPServer   string `json:"ssdp_server,omitempty"`
	SSDPLocation string `json:"ssdp_location,omitempty"`
	RTSPServer   string `json:"rtsp_server,omitempty"`

	Streams     []StreamProfile   `json:"streams,omitempty"`
	HTTPHeaders map[string]string `json:"http_headers,omitempty"`

	DiscoveredAt time.Time `json:"discovered_at"`
}

// DiscoveryConfig controls how the discovery engine operates.
type DiscoveryConfig struct {
	Subnet             string                `json:"subnet"`
	ProbeTimeout       time.Duration         `json:"probe_timeout"`
	EnableWSDiscovery  bool                  `json:"enable_ws_discovery"`
	EnableSSDP         bool                  `json:"enable_ssdp"`
	EnablePortScan     bool                  `json:"enable_port_scan"`
	EnableRTSPProbe    bool                  `json:"enable_rtsp_probe"`
	ScanPorts          []int                 `json:"scan_ports,omitempty"`
	MaxConcurrentScans int                   `json:"max_concurrent_scans,omitempty"`
	Credentials        []DiscoveryCredential `json:"credentials,omitempty"`
	ExcludeModels      []string              `json:"exclude_models,omitempty"`
	ExcludeRTSPServers []string              `json:"exclude_rtsp_servers,omitempty"`
}

// DiscoveryCredential is a username/password pair to try during device probing.
type DiscoveryCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// DefaultDiscoveryConfig returns a standard discovery configuration.
func DefaultDiscoveryConfig(subnet string) *DiscoveryConfig {
	return &DiscoveryConfig{
		Subnet:             subnet,
		ProbeTimeout:       500 * time.Millisecond,
		EnableWSDiscovery:  true,
		EnableSSDP:         true,
		EnablePortScan:     true,
		EnableRTSPProbe:    true,
		ScanPorts:          DefaultScanPorts(),
		MaxConcurrentScans: 512,
		ExcludeModels:      DefaultExcludeModels(),
		ExcludeRTSPServers: DefaultExcludeRTSPServers(),
	}
}

// DefaultExcludeModels returns model substrings that identify non-camera devices.
func DefaultExcludeModels() []string {
	return []string{"vsaasedgebox", "videomanagementsystem"}
}

// DefaultExcludeRTSPServers returns RTSP Server header substrings that identify re-streaming servers.
func DefaultExcludeRTSPServers() []string {
	return []string{"vrtsp"}
}

// DefaultScanPorts returns the default ports to scan for camera detection.
func DefaultScanPorts() []int {
	return []int{80, 37777, 8000, 34567}
}

// ParseSubnetIPs returns all host IPs in a CIDR subnet.
func ParseSubnetIPs(cidr string) ([]net.IP, error) {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil, err
	}

	var ips []net.IP
	for curr := ip.Mask(ipnet.Mask); ipnet.Contains(curr); incrementIP(curr) {
		ipCopy := make(net.IP, len(curr))
		copy(ipCopy, curr)
		ips = append(ips, ipCopy)
	}

	if len(ips) > 2 {
		ips = ips[1 : len(ips)-1]
	}

	return ips, nil
}

func incrementIP(ip net.IP) {
	for j := len(ip) - 1; j >= 0; j-- {
		ip[j]++
		if ip[j] > 0 {
			break
		}
	}
}
