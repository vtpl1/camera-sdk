// Package onvif provides an ONVIF protocol adapter for camera device management.
package onvif

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/internal/httpx"
)

// Adapter implements the DeviceAdapter interface using ONVIF SOAP/WS-Security protocol.
type Adapter struct {
	// portCache memoises the result of resolveAddr per host so a probe
	// only happens once per (host, adapter) pair. The map values are the
	// addr-with-port string the rest of the adapter should use, e.g.
	// "172.16.0.8:8000" for a camera whose ONVIF service is on 8000.
	portCache sync.Map
}

// New creates a new ONVIF protocol adapter.
func New() *Adapter { return &Adapter{} }

// Vendor returns the ONVIF vendor type.
func (a *Adapter) Vendor() camera.VendorType { return camera.VendorONVIF }

// onvifPortCandidates lists the addr suffixes the adapter probes when no
// explicit port is supplied. Order matters: the default :80 (no suffix)
// comes first because it works for the majority of cameras; the rest are
// the well-known alternates seen in the wild.
//
//   - 8000: Infinova IPCs, some Hikvision NVRs, several XMEye-derived OEMs
//   - 8080: a handful of Sony / older HD cameras
//   - 2020: Avigilon
//   - 8899: bare XMEye IPCs
var onvifAlternatePorts = []string{"8000", "8080", "2020", "8899"}

// resolveAddr returns addr with an explicit port that is known to host an
// ONVIF service. If addr already includes a port, it is returned unchanged.
// Otherwise the adapter probes the default HTTP port followed by the entries
// in onvifAlternatePorts and caches whichever one responds first; subsequent
// calls for the same host hit the cache. If nothing responds, the original
// addr is cached and returned so the caller can produce a meaningful error
// from the regular code path.
func (a *Adapter) resolveAddr(ctx context.Context, addr string, creds camera.DeviceCredentials) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr // explicit port — caller knows best
	}
	if cached, ok := a.portCache.Load(addr); ok {
		if s, ok := cached.(string); ok {
			return s
		}
	}

	candidates := make([]string, 0, len(onvifAlternatePorts)+1)
	candidates = append(candidates, addr) // implicit :80
	for _, port := range onvifAlternatePorts {
		candidates = append(candidates, addr+":"+port)
	}

	for _, candidate := range candidates {
		if a.onvifReachable(ctx, candidate, creds) {
			a.portCache.Store(addr, candidate)
			return candidate
		}
	}

	a.portCache.Store(addr, addr)
	return addr
}

// onvifReachable returns true if a short GetDeviceInformation probe to addr
// produces any response that suggests the ONVIF service exists at this
// host:port — including SOAP-level auth faults (HTTP 400 / 401), not just
// 200 OK. This way an authentication mismatch on the right port is
// distinguishable from "wrong port entirely".
func (a *Adapter) onvifReachable(ctx context.Context, addr string, creds camera.DeviceCredentials) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	body := soapEnvelope(creds, `<GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
	resp, err := doSOAPWithCreds(probeCtx, deviceServiceURL(addr), body, creds.Username, creds.Password)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusBadRequest, http.StatusUnauthorized:
		return true
	}
	return false
}

// DeviceInfo retrieves device information via ONVIF SOAP.
func (a *Adapter) DeviceInfo(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.DeviceInfo, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
	resp, err := doSOAP(ctx, deviceServiceURL(addr), body)
	if err != nil {
		return nil, classifyError("DeviceInfo", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := readSOAPBody(resp)
	if err != nil {
		return nil, classifyError("DeviceInfo", err)
	}
	info := &camera.DeviceInfo{
		Manufacturer: extractXMLTag(data, "Manufacturer"),
		Model:        extractXMLTag(data, "Model"),
		Firmware:     extractXMLTag(data, "FirmwareVersion"),
		SerialNumber: extractXMLTag(data, "SerialNumber"),
		HardwareID:   extractXMLTag(data, "HardwareId"),
	}

	return info, nil
}

// readSOAPBody reads and returns the SOAP response body as a string. If
// the body contains a SOAP env:Fault, the fault is returned as the error
// so the caller can short-circuit instead of producing an empty result
// from a missing-element parse.
func readSOAPBody(resp *http.Response) (string, error) {
	data, err := httpx.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	s := string(data)
	if fault := parseSOAPFault(s); fault != nil {
		return s, fault
	}
	return s, nil
}

// StreamProfiles returns available streaming profiles via ONVIF media service.
func (a *Adapter) StreamProfiles(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.StreamProfile, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	mediaURLs := a.discoverMediaServiceURLs(ctx, addr, creds)
	profileTokens, workingURL, faultErr := a.getProfileTokens(ctx, mediaURLs, creds)
	if len(profileTokens) == 0 {
		if faultErr != nil {
			return nil, classifyError("StreamProfiles", faultErr)
		}
		return nil, nil
	}

	var profiles []camera.StreamProfile
	for i, token := range profileTokens {
		uriBody := soapEnvelope(creds, fmt.Sprintf(
			`<GetStreamUri xmlns="http://www.onvif.org/ver10/media/wsdl">
				<StreamSetup>
					<Stream xmlns="http://www.onvif.org/ver10/schema">RTP-Unicast</Stream>
					<Transport xmlns="http://www.onvif.org/ver10/schema"><Protocol>RTSP</Protocol></Transport>
				</StreamSetup>
				<ProfileToken>%s</ProfileToken>
			</GetStreamUri>`, token))
		uriResp, err := doSOAPWithCreds(ctx, workingURL, uriBody, creds.Username, creds.Password)
		if err != nil {
			continue
		}
		uriData, readErr := httpx.ReadAll(uriResp.Body)
		_ = uriResp.Body.Close()
		if readErr != nil {
			continue
		}

		uri := html.UnescapeString(extractXMLTag(string(uriData), "Uri"))
		label := "main"
		if i > 0 {
			label = "sub"
		}

		profiles = append(profiles, camera.StreamProfile{
			ID:       token,
			Label:    label,
			Protocol: camera.ProtocolRTSP,
			URI:      uri,
		})
	}

	return profiles, nil
}

func (a *Adapter) discoverMediaServiceURLs(ctx context.Context, addr string, creds camera.DeviceCredentials) []string {
	// Try GetCapabilities without Category first (older Vivotek firmware
	// rejects "<Category>All</Category>" with ter:Namespace; modern
	// cameras default to All when the element is omitted). If that
	// returns nothing useful, fall back to the explicit Category form.
	discovered := a.fetchXAddrs(ctx, addr, creds, "")
	if !containsMediaXAddr(discovered) {
		fallback := a.fetchXAddrs(ctx, addr, creds, `<Category>All</Category>`)
		for _, x := range fallback {
			if !containsString(discovered, x) {
				discovered = append(discovered, x)
			}
		}
	}

	fallbacks := []string{
		mediaServiceURL(addr),
		fmt.Sprintf("http://%s/onvif/services", addr),
		fmt.Sprintf("http://%s/onvif/Media", addr),
		fmt.Sprintf("http://%s/onvif/media", addr),
	}
	for _, fb := range fallbacks {
		if !containsString(discovered, fb) {
			discovered = append(discovered, fb)
		}
	}

	return discovered
}

func containsString(ss []string, s string) bool {
	return slices.Contains(ss, s)
}

// fetchXAddrs sends a GetCapabilities request whose body element is
// "<GetCapabilities>" + categoryFragment + "</GetCapabilities>" and parses
// XAddr URLs out of the response. The categoryFragment is empty for the
// "no Category element" form and "<Category>All</Category>" for the
// strict form. Returns an empty slice on any error or fault.
func (a *Adapter) fetchXAddrs(ctx context.Context, addr string, creds camera.DeviceCredentials, categoryFragment string) []string {
	body := soapEnvelope(creds, `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl">`+categoryFragment+`</GetCapabilities>`)
	resp, err := doSOAPWithCreds(ctx, deviceServiceURL(addr), body, creds.Username, creds.Password)
	if err != nil {
		return nil
	}
	data, readErr := readSOAPBody(resp)
	_ = resp.Body.Close()
	if readErr != nil {
		return nil
	}
	xaddrs := extractXMLTags(data, "XAddr")
	out := make([]string, 0, len(xaddrs))
	for _, x := range xaddrs {
		if !strings.HasPrefix(x, "http") {
			continue
		}
		if strings.Contains(strings.ToLower(x), "media") {
			out = append([]string{x}, out...) // media services first
		} else if !containsString(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// containsMediaXAddr reports whether any URL in xaddrs looks like an ONVIF
// media-service endpoint. Used to decide whether the no-Category
// GetCapabilities response was good enough to skip the strict-Category retry.
func containsMediaXAddr(xaddrs []string) bool {
	for _, x := range xaddrs {
		if strings.Contains(strings.ToLower(x), "media") {
			return true
		}
	}
	return false
}

// getProfileTokens iterates the candidate media-service URLs and returns
// the first non-empty list of profile tokens it can extract, along with
// the URL that produced them. When no URL yields tokens, the last SOAP
// fault encountered is returned as an error so the caller can surface
// "ter:NotAuthorized" instead of an empty result.
func (a *Adapter) getProfileTokens(ctx context.Context, urls []string, creds camera.DeviceCredentials) ([]string, string, error) {
	var lastFault error
	tryNamespace := func(mURL, ns string) ([]string, error) {
		body := soapEnvelope(creds, `<GetProfiles xmlns="`+ns+`"/>`)
		resp, err := doSOAPWithCreds(ctx, mURL, body, creds.Username, creds.Password)
		if err != nil {
			return nil, nil
		}
		data, readErr := httpx.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, nil
		}
		s := string(data)
		if fault := parseSOAPFault(s); fault != nil {
			return nil, fault
		}
		return extractXMLAttributes(s, "Profiles", "token"), nil
	}

	for _, mURL := range urls {
		for _, ns := range []string{
			"http://www.onvif.org/ver10/media/wsdl",
			"http://www.onvif.org/ver20/media/wsdl",
		} {
			tokens, fault := tryNamespace(mURL, ns)
			if len(tokens) > 0 {
				return tokens, mURL, nil
			}
			if fault != nil {
				lastFault = fault
			}
		}
	}

	return nil, "", lastFault
}

// VideoEncoderConfig retrieves video encoder settings for a profile.
func (a *Adapter) VideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string) (*camera.VideoEncoderConfig, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, fmt.Sprintf(
		`<GetVideoEncoderConfiguration xmlns="http://www.onvif.org/ver10/media/wsdl">
			<ConfigurationToken>%s</ConfigurationToken>
		</GetVideoEncoderConfiguration>`, profileID))
	resp, err := doSOAP(ctx, mediaServiceURL(addr), body)
	if err != nil {
		return nil, classifyError("VideoEncoderConfig", err)
	}
	defer func() { _ = resp.Body.Close() }()

	s, err := readSOAPBody(resp)
	if err != nil {
		return nil, classifyError("VideoEncoderConfig", err)
	}

	cfg := &camera.VideoEncoderConfig{ProfileID: profileID}

	switch strings.ToUpper(extractXMLTag(s, "Encoding")) {
	case "H264":
		cfg.Codec = camera.CodecH264
	case "H265":
		cfg.Codec = camera.CodecH265
	case "JPEG":
		cfg.Codec = camera.CodecMJPEG
	}

	_, _ = fmt.Sscanf(extractXMLTag(s, "Width"), "%d", &cfg.Resolution.Width)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Height"), "%d", &cfg.Resolution.Height)
	_, _ = fmt.Sscanf(extractXMLTag(s, "FrameRateLimit"), "%d", &cfg.FPS)
	_, _ = fmt.Sscanf(extractXMLTag(s, "BitrateLimit"), "%d", &cfg.BitrateKbps)
	_, _ = fmt.Sscanf(extractXMLTag(s, "GovLength"), "%d", &cfg.GOPLength)

	return cfg, nil
}

// SetVideoEncoderConfig applies video encoder settings for a profile.
func (a *Adapter) SetVideoEncoderConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, profileID string, cfg *camera.VideoEncoderConfig) error {
	addr = a.resolveAddr(ctx, addr, creds)
	encoding := "H264"
	if cfg.Codec == camera.CodecH265 {
		encoding = "H265"
	}

	body := soapEnvelope(creds, fmt.Sprintf(
		`<SetVideoEncoderConfiguration xmlns="http://www.onvif.org/ver10/media/wsdl">
			<Configuration token="%s">
				<Encoding>%s</Encoding>
				<Resolution><Width>%d</Width><Height>%d</Height></Resolution>
				<RateControl>
					<FrameRateLimit>%d</FrameRateLimit>
					<BitrateLimit>%d</BitrateLimit>
				</RateControl>
			</Configuration>
			<ForcePersistence>true</ForcePersistence>
		</SetVideoEncoderConfiguration>`,
		profileID, encoding, cfg.Resolution.Width, cfg.Resolution.Height, cfg.FPS, cfg.BitrateKbps))
	resp, err := doSOAP(ctx, mediaServiceURL(addr), body)
	if err != nil {
		return classifyError("SetVideoEncoderConfig", err)
	}
	_ = resp.Body.Close()
	return nil
}

// NetworkConfig retrieves network interface settings.
func (a *Adapter) NetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.NetworkConfig, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<GetNetworkInterfaces xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
	resp, err := doSOAP(ctx, deviceServiceURL(addr), body)
	if err != nil {
		return nil, classifyError("NetworkConfig", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := readSOAPBody(resp)
	if err != nil {
		return nil, classifyError("NetworkConfig", err)
	}
	cfg := &camera.NetworkConfig{
		IPAddress: extractXMLTag(data, "Address"),
	}

	return cfg, nil
}

// SetNetworkConfig applies network interface settings.
func (a *Adapter) SetNetworkConfig(ctx context.Context, addr string, creds camera.DeviceCredentials, cfg *camera.NetworkConfig) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, fmt.Sprintf(
		`<SetNetworkInterfaces xmlns="http://www.onvif.org/ver10/device/wsdl">
			<InterfaceToken>eth0</InterfaceToken>
			<NetworkInterface>
				<IPv4><DHCP>%t</DHCP></IPv4>
			</NetworkInterface>
		</SetNetworkInterfaces>`, cfg.DHCPEnabled))
	resp, err := doSOAP(ctx, deviceServiceURL(addr), body)
	if err != nil {
		return classifyError("SetNetworkConfig", err)
	}
	_ = resp.Body.Close()
	return nil
}

// ImagingSettings retrieves image quality settings.
func (a *Adapter) ImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials) (*camera.ImagingSettings, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<GetImagingSettings xmlns="http://www.onvif.org/ver20/imaging/wsdl">
		<VideoSourceToken>VideoSource_1</VideoSourceToken>
	</GetImagingSettings>`)
	resp, err := doSOAP(ctx, imagingServiceURL(addr), body)
	if err != nil {
		return nil, classifyError("ImagingSettings", err)
	}
	defer func() { _ = resp.Body.Close() }()

	s, err := readSOAPBody(resp)
	if err != nil {
		return nil, classifyError("ImagingSettings", err)
	}

	settings := &camera.ImagingSettings{}
	_, _ = fmt.Sscanf(extractXMLTag(s, "Brightness"), "%f", &settings.Brightness)
	_, _ = fmt.Sscanf(extractXMLTag(s, "ColorSaturation"), "%f", &settings.Saturation)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Contrast"), "%f", &settings.Contrast)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Sharpness"), "%f", &settings.Sharpness)

	return settings, nil
}

// SetImagingSettings applies image quality settings.
func (a *Adapter) SetImagingSettings(ctx context.Context, addr string, creds camera.DeviceCredentials, settings *camera.ImagingSettings) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, fmt.Sprintf(
		`<SetImagingSettings xmlns="http://www.onvif.org/ver20/imaging/wsdl">
			<VideoSourceToken>VideoSource_1</VideoSourceToken>
			<ImagingSettings>
				<Brightness>%.1f</Brightness>
				<ColorSaturation>%.1f</ColorSaturation>
				<Contrast>%.1f</Contrast>
				<Sharpness>%.1f</Sharpness>
			</ImagingSettings>
		</SetImagingSettings>`,
		settings.Brightness, settings.Saturation, settings.Contrast, settings.Sharpness))
	resp, err := doSOAP(ctx, imagingServiceURL(addr), body)
	if err != nil {
		return classifyError("SetImagingSettings", err)
	}
	_ = resp.Body.Close()
	return nil
}

// ContinuousMove starts continuous PTZ movement.
func (a *Adapter) ContinuousMove(ctx context.Context, addr string, creds camera.DeviceCredentials, pan, tilt, zoom float64) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, fmt.Sprintf(
		`<ContinuousMove xmlns="http://www.onvif.org/ver20/ptz/wsdl">
			<ProfileToken>MainProfile</ProfileToken>
			<Velocity>
				<PanTilt x="%.2f" y="%.2f" xmlns="http://www.onvif.org/ver10/schema"/>
				<Zoom x="%.2f" xmlns="http://www.onvif.org/ver10/schema"/>
			</Velocity>
		</ContinuousMove>`, pan, tilt, zoom))
	resp, err := doSOAP(ctx, ptzServiceURL(addr), body)
	if err != nil {
		return classifyError("ContinuousMove", err)
	}
	_ = resp.Body.Close()
	return nil
}

// StopPTZ stops PTZ movement.
func (a *Adapter) StopPTZ(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<Stop xmlns="http://www.onvif.org/ver20/ptz/wsdl">
		<ProfileToken>MainProfile</ProfileToken>
		<PanTilt>true</PanTilt>
		<Zoom>true</Zoom>
	</Stop>`)
	resp, err := doSOAP(ctx, ptzServiceURL(addr), body)
	if err != nil {
		return classifyError("StopPTZ", err)
	}
	_ = resp.Body.Close()
	return nil
}

// ListPresets returns available PTZ presets.
func (a *Adapter) ListPresets(ctx context.Context, addr string, creds camera.DeviceCredentials) ([]camera.PTZPreset, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<GetPresets xmlns="http://www.onvif.org/ver20/ptz/wsdl">
		<ProfileToken>MainProfile</ProfileToken>
	</GetPresets>`)
	resp, err := doSOAP(ctx, ptzServiceURL(addr), body)
	if err != nil {
		return nil, classifyError("ListPresets", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := readSOAPBody(resp)
	if err != nil {
		return nil, classifyError("ListPresets", err)
	}
	tokens := extractXMLAttributes(data, "Preset", "token")
	names := extractXMLTags(data, "Name")

	var presets []camera.PTZPreset
	for i, token := range tokens {
		name := token
		if i < len(names) {
			name = names[i]
		}
		presets = append(presets, camera.PTZPreset{ID: token, Name: name})
	}
	return presets, nil
}

// GotoPreset moves the camera to a PTZ preset position.
func (a *Adapter) GotoPreset(ctx context.Context, addr string, creds camera.DeviceCredentials, presetID string) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, fmt.Sprintf(
		`<GotoPreset xmlns="http://www.onvif.org/ver20/ptz/wsdl">
			<ProfileToken>MainProfile</ProfileToken>
			<PresetToken>%s</PresetToken>
		</GotoPreset>`, presetID))
	resp, err := doSOAP(ctx, ptzServiceURL(addr), body)
	if err != nil {
		return classifyError("GotoPreset", err)
	}
	_ = resp.Body.Close()
	return nil
}

// SystemTime retrieves the device system clock.
func (a *Adapter) SystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials) (time.Time, error) {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<GetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
	resp, err := doSOAP(ctx, deviceServiceURL(addr), body)
	if err != nil {
		return time.Time{}, classifyError("SystemTime", err)
	}
	defer func() { _ = resp.Body.Close() }()

	s, err := readSOAPBody(resp)
	if err != nil {
		return time.Time{}, classifyError("SystemTime", err)
	}

	var year, month, day, hour, minute, second int
	_, _ = fmt.Sscanf(extractXMLTag(s, "Year"), "%d", &year)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Month"), "%d", &month)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Day"), "%d", &day)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Hour"), "%d", &hour)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Minute"), "%d", &minute)
	_, _ = fmt.Sscanf(extractXMLTag(s, "Second"), "%d", &second)

	return time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC), nil
}

// SetSystemTime sets the device system clock.
func (a *Adapter) SetSystemTime(ctx context.Context, addr string, creds camera.DeviceCredentials, t time.Time) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, fmt.Sprintf(
		`<SetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl">
			<DateTimeType>Manual</DateTimeType>
			<DaylightSavings>false</DaylightSavings>
			<UTCDateTime>
				<Time><Hour>%d</Hour><Minute>%d</Minute><Second>%d</Second></Time>
				<Date><Year>%d</Year><Month>%d</Month><Day>%d</Day></Date>
			</UTCDateTime>
		</SetSystemDateAndTime>`, t.Hour(), t.Minute(), t.Second(), t.Year(), int(t.Month()), t.Day()))
	resp, err := doSOAP(ctx, deviceServiceURL(addr), body)
	if err != nil {
		return classifyError("SetSystemTime", err)
	}
	_ = resp.Body.Close()
	return nil
}

// Reboot restarts the device.
func (a *Adapter) Reboot(ctx context.Context, addr string, creds camera.DeviceCredentials) error {
	addr = a.resolveAddr(ctx, addr, creds)
	body := soapEnvelope(creds, `<SystemReboot xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
	resp, err := doSOAP(ctx, deviceServiceURL(addr), body)
	if err != nil {
		return classifyError("Reboot", err)
	}
	_ = resp.Body.Close()
	return nil
}

// SOAP/WS-Security helpers.

func deviceServiceURL(addr string) string { return fmt.Sprintf("http://%s/onvif/device_service", addr) }
func mediaServiceURL(addr string) string  { return fmt.Sprintf("http://%s/onvif/media_service", addr) }
func imagingServiceURL(addr string) string {
	return fmt.Sprintf("http://%s/onvif/imaging_service", addr)
}
func ptzServiceURL(addr string) string { return fmt.Sprintf("http://%s/onvif/ptz_service", addr) }

func soapEnvelope(creds camera.DeviceCredentials, body string) string {
	securityHeader := ""
	if creds.Username != "" {
		nonce := make([]byte, 16)
		_, _ = rand.Read(nonce)
		created := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		h := sha1.New()
		h.Write(nonce)
		h.Write([]byte(created))
		h.Write([]byte(creds.Password))
		digest := base64.StdEncoding.EncodeToString(h.Sum(nil))
		nonceB64 := base64.StdEncoding.EncodeToString(nonce)

		securityHeader = fmt.Sprintf(`
		<Security xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" s:mustUnderstand="1">
			<UsernameToken>
				<Username>%s</Username>
				<Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">%s</Password>
				<Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">%s</Nonce>
				<Created xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">%s</Created>
			</UsernameToken>
		</Security>`, creds.Username, digest, nonceB64, created)
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope">
	<s:Header>%s</s:Header>
	<s:Body>%s</s:Body>
</s:Envelope>`, securityHeader, body)
}

func doSOAP(ctx context.Context, url, body string) (*http.Response, error) {
	return doSOAPWithCreds(ctx, url, body, "", "")
}

func doSOAPWithCreds(ctx context.Context, url, body, username, password string) (*http.Response, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	contentType := soapContentType(body)

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusUnauthorized && username != "" {
		_ = resp.Body.Close()
		challenge := resp.Header.Get("WWW-Authenticate")

		if strings.HasPrefix(challenge, "Digest ") {
			resp, err = doDigestAuth(reqCtx, client, url, body, username, password, challenge)
		} else {
			var req2 *http.Request
			req2, err = http.NewRequestWithContext(reqCtx, http.MethodPost, url, strings.NewReader(body))
			if err == nil {
				req2.Header.Set("Content-Type", contentType)
				req2.SetBasicAuth(username, password)
				resp, err = client.Do(req2)
			}
		}
		if err != nil {
			return nil, err
		}
	}

	// Drain the body now while reqCtx is still alive, then hand back a
	// response whose Body is an in-memory reader. Without this the
	// deferred cancel() above invalidates resp.Body for the caller and
	// every subsequent ReadAll fails with "context canceled".
	data, err := httpx.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("read soap response body: %w", err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

func doDigestAuth(ctx context.Context, client *http.Client, url, body, username, password, challenge string) (*http.Response, error) {
	params := parseDigestChallenge(challenge)
	realm := params["realm"]
	nonce := params["nonce"]
	qop := params["qop"]
	opaque := params["opaque"]

	cnonceBytes := make([]byte, 8)
	_, _ = rand.Read(cnonceBytes)
	cnonce := hex.EncodeToString(cnonceBytes)
	nc := "00000001"

	ha1 := md5hex(username + ":" + realm + ":" + password)
	ha2 := md5hex("POST:" + url)

	var response string
	if qop == "auth" || strings.Contains(qop, "auth") {
		response = md5hex(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":auth:" + ha2)
	} else {
		response = md5hex(ha1 + ":" + nonce + ":" + ha2)
	}

	authHeader := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`,
		username, realm, nonce, url, response)
	if qop != "" {
		authHeader += fmt.Sprintf(`, qop=auth, nc=%s, cnonce="%s"`, nc, cnonce)
	}
	if opaque != "" {
		authHeader += fmt.Sprintf(`, opaque="%s"`, opaque)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", soapContentType(body))
	req.Header.Set("Authorization", authHeader)
	return client.Do(req)
}

// soapBodyActionRe matches the first child element inside a SOAP envelope's
// Body element so its namespace + local name can be assembled into a SOAP
// action URI. The element-prefix on Body and the operation are accepted as
// any namespace prefix to handle env:, SOAP-ENV:, s:, etc.
var soapBodyActionRe = regexp.MustCompile(`(?s)<[a-zA-Z][\w-]*:?Body[^>]*>\s*<(\w+)\s+xmlns="([^"]+)"`)

// soapContentType returns the Content-Type header value for a SOAP request,
// including the action attribute when the action can be derived from the
// envelope. Cameras like Vivotek WDS024 require Content-Type to carry the
// action; well-behaved cameras ignore the extra attribute.
func soapContentType(envelope string) string {
	const base = "application/soap+xml; charset=utf-8"
	m := soapBodyActionRe.FindStringSubmatch(envelope)
	if len(m) != 3 {
		return base
	}
	action := strings.TrimRight(m[2], "/") + "/" + m[1]
	return base + `; action="` + action + `"`
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func parseDigestChallenge(header string) map[string]string {
	params := make(map[string]string)
	s := strings.TrimPrefix(header, "Digest ")
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		params[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return params
}

func extractXMLTag(data, tag string) string {
	open := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	if idx := strings.Index(data, open); idx >= 0 {
		end := strings.Index(data[idx:], closeTag)
		if end >= 0 {
			return data[idx+len(open) : idx+end]
		}
	}
	for _, prefix := range []string{"tds:", "tt:", "tr2:", "trt:", "timg:", "tptz:"} {
		open = "<" + prefix + tag + ">"
		closeTag = "</" + prefix + tag + ">"
		if idx := strings.Index(data, open); idx >= 0 {
			end := strings.Index(data[idx:], closeTag)
			if end >= 0 {
				return data[idx+len(open) : idx+end]
			}
		}
	}
	return ""
}

func extractXMLTags(data, tag string) []string {
	var results []string
	remaining := data
	for {
		val := extractXMLTag(remaining, tag)
		if val == "" {
			break
		}
		results = append(results, val)
		idx := strings.Index(remaining, val) + len(val)
		if idx >= len(remaining) {
			break
		}
		remaining = remaining[idx:]
	}
	return results
}

func extractXMLAttributes(data, tag, attr string) []string {
	var results []string
	search := fmt.Sprintf(`<%s `, tag)
	remaining := data
	for {
		idx := strings.Index(remaining, search)
		if idx < 0 {
			for _, prefix := range []string{"trt:", "tt:", "tptz:"} {
				search2 := fmt.Sprintf(`<%s%s `, prefix, tag)
				idx = strings.Index(remaining, search2)
				if idx >= 0 {
					search = search2
					break
				}
			}
			if idx < 0 {
				break
			}
		}
		attrSearch := attr + `="`
		attrIdx := strings.Index(remaining[idx:], attrSearch)
		if attrIdx < 0 {
			break
		}
		valStart := idx + attrIdx + len(attrSearch)
		valEnd := strings.IndexByte(remaining[valStart:], '"')
		if valEnd < 0 {
			break
		}
		results = append(results, remaining[valStart:valStart+valEnd])
		remaining = remaining[valStart+valEnd:]
	}
	return results
}

// Ensure xml import is used.
var _ = xml.Name{}

var _ camera.DeviceAdapter = (*Adapter)(nil)
