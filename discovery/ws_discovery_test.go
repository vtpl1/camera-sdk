package discovery

import (
	"reflect"
	"testing"

	"github.com/vtpl1/camera-sdk/camera"
)

type wsDiscoveryCase struct {
	name              string
	body              string
	ip                string
	wantNil           bool
	wantEndpoint      string
	wantPort          int
	wantManufacturer  string
	wantVendor        string
	wantHostname      string
	wantModel         string
	wantScopesAtLeast int
}

func TestParseWSDiscoveryResponse(t *testing.T) {
	tests := []wsDiscoveryCase{
		{
			name: "axis ProbeMatch with full scopes",
			ip:   "192.0.2.10",
			body: `<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope">
				<env:Body>
					<d:ProbeMatches xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery">
						<d:ProbeMatch>
							<d:XAddrs>http://192.0.2.10:8080/onvif/device_service</d:XAddrs>
							<d:Scopes>onvif://www.onvif.org/type/video_encoder onvif://www.onvif.org/Manufacturer/AXIS onvif://www.onvif.org/hardware/M3045-V onvif://www.onvif.org/name/AXIS-M3045</d:Scopes>
						</d:ProbeMatch>
					</d:ProbeMatches>
				</env:Body>
			</env:Envelope>`,
			wantEndpoint:      "http://192.0.2.10:8080/onvif/device_service",
			wantPort:          8080,
			wantManufacturer:  "axis",
			wantVendor:        "axis",
			wantHostname:      "axis-m3045",
			wantModel:         "m3045-v",
			wantScopesAtLeast: 4,
		},
		{
			name: "hikvision with multiple xaddrs takes first",
			ip:   "10.0.0.5",
			body: `<env:Envelope>
				<d:XAddrs>http://10.0.0.5:80/onvif/device_service http://[fe80::1]:80/onvif/device_service</d:XAddrs>
				<d:Scopes>onvif://www.onvif.org/Manufacturer/HIKVISION onvif://www.onvif.org/hardware/DS-2CD2143G0</d:Scopes>
			</env:Envelope>`,
			wantEndpoint:     "http://10.0.0.5:80/onvif/device_service",
			wantPort:         80,
			wantManufacturer: "hikvision",
			wantVendor:       "hikvision",
			wantModel:        "ds-2cd2143g0",
		},
		{
			name: "missing xaddrs leaves endpoint empty",
			ip:   "172.16.0.1",
			body: `<env:Envelope>
				<d:Scopes>onvif://www.onvif.org/Manufacturer/Reolink</d:Scopes>
			</env:Envelope>`,
			wantManufacturer: "reolink",
			wantVendor:       "reolink",
		},
		{
			name: "endpoint without port leaves wantPort=0",
			ip:   "192.0.2.20",
			body: `<env:Envelope>
				<d:XAddrs>http://camera.local/onvif/device_service</d:XAddrs>
			</env:Envelope>`,
			wantEndpoint: "http://camera.local/onvif/device_service",
			wantPort:     0,
		},
		{
			name: "unknown manufacturer is recorded but not normalized",
			ip:   "192.0.2.30",
			body: `<env:Envelope>
				<d:Scopes>onvif://www.onvif.org/Manufacturer/AcmeCorp</d:Scopes>
			</env:Envelope>`,
			wantManufacturer: "acmecorp",
			wantVendor:       "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseWSDiscoveryResponse([]byte(tt.body), tt.ip)
			verifyDiscoveredDevice(t, tt, got)
		})
	}
}

func verifyDiscoveredDevice(t *testing.T, tt wsDiscoveryCase, got *camera.DiscoveredDevice) {
	t.Helper()
	if tt.wantNil {
		if got != nil {
			t.Fatalf("expected nil, got %+v", got)
		}
		return
	}
	if got == nil {
		t.Fatalf("expected non-nil DiscoveredDevice")
	}
	checkScalarFields(t, tt, got)
	checkOptionalFields(t, tt, got)
	checkVendorMetadata(t, tt, got)
	if !reflect.DeepEqual(got.Methods, []camera.DiscoveryMethod{camera.DiscoveryWS}) {
		t.Errorf("Methods = %v, want [DiscoveryWS]", got.Methods)
	}
}

func checkScalarFields(t *testing.T, tt wsDiscoveryCase, got *camera.DiscoveredDevice) {
	t.Helper()
	if got.IPAddress != tt.ip {
		t.Errorf("IPAddress = %q, want %q", got.IPAddress, tt.ip)
	}
	if got.ONVIFEndpoint != tt.wantEndpoint {
		t.Errorf("ONVIFEndpoint = %q, want %q", got.ONVIFEndpoint, tt.wantEndpoint)
	}
	if got.ONVIFPort != tt.wantPort {
		t.Errorf("ONVIFPort = %d, want %d", got.ONVIFPort, tt.wantPort)
	}
	if got.Manufacturer != tt.wantManufacturer {
		t.Errorf("Manufacturer = %q, want %q", got.Manufacturer, tt.wantManufacturer)
	}
	if got.Vendor != tt.wantVendor {
		t.Errorf("Vendor = %q, want %q", got.Vendor, tt.wantVendor)
	}
}

func checkOptionalFields(t *testing.T, tt wsDiscoveryCase, got *camera.DiscoveredDevice) {
	t.Helper()
	if tt.wantHostname != "" && got.Hostname != tt.wantHostname {
		t.Errorf("Hostname = %q, want %q", got.Hostname, tt.wantHostname)
	}
	if tt.wantModel != "" && got.Model != tt.wantModel {
		t.Errorf("Model = %q, want %q", got.Model, tt.wantModel)
	}
	if tt.wantScopesAtLeast > 0 && len(got.ONVIFScopes) < tt.wantScopesAtLeast {
		t.Errorf("got %d scopes, want at least %d", len(got.ONVIFScopes), tt.wantScopesAtLeast)
	}
}

// checkVendorMetadata verifies that VendorSource and VendorConfidence are
// only populated when manufacturer normalization actually produced a vendor.
func checkVendorMetadata(t *testing.T, tt wsDiscoveryCase, got *camera.DiscoveredDevice) {
	t.Helper()
	if tt.wantVendor == "" {
		return
	}
	if got.VendorSource != "ws_discovery" {
		t.Errorf("VendorSource = %q, want %q", got.VendorSource, "ws_discovery")
	}
	if got.VendorConfidence != camera.VendorConfidenceHigh {
		t.Errorf("VendorConfidence = %v, want High", got.VendorConfidence)
	}
}

// FuzzParseWSDiscoveryResponse ensures the WS-Discovery response parser is
// panic-free across arbitrary input bytes. The IP is held constant; the body
// is the only fuzzed dimension.
func FuzzParseWSDiscoveryResponse(f *testing.F) {
	seeds := [][]byte{
		[]byte(""),
		[]byte("not xml"),
		[]byte(`<d:XAddrs>http://10.0.0.1:80/onvif/device_service</d:XAddrs>`),
		[]byte(`<d:Scopes>onvif://www.onvif.org/Manufacturer/AXIS</d:Scopes>`),
		[]byte(`<d:XAddrs>broken`),
		[]byte(`<d:XAddrs></d:XAddrs><d:Scopes></d:Scopes>`),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		dev := parseWSDiscoveryResponse(data, "192.0.2.1")
		// Function always returns non-nil per its current contract.
		if dev == nil {
			t.Fatal("parseWSDiscoveryResponse returned nil")
		}
		if dev.ONVIFPort < 0 || dev.ONVIFPort > 65535 {
			t.Errorf("ONVIFPort out of range: %d", dev.ONVIFPort)
		}
	})
}
