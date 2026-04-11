// Command discover finds IP cameras on a subnet (via ONVIF WS-Discovery,
// SSDP, port scan, and RTSP probe) or, when given a -csv inventory, projects
// that inventory through the SDK's RTSP template registry into a
// channels.json file ready for downstream consumption.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/discovery"
	"github.com/vtpl1/camera-sdk/onvif"
	"github.com/vtpl1/camera-sdk/registry"
)

func main() {
	subnet := flag.String("subnet", "", "CIDR subnet to scan (e.g. 192.168.1.0/24)")
	timeout := flag.Duration("timeout", 3*time.Second, "probe timeout")
	jsonOut := flag.Bool("json", false, "output network-scan results as JSON")
	enrich := flag.Bool("enrich", false, "enrich discovered devices with device info and stream profiles")
	username := flag.String("user", "admin", "credential username for enrichment")
	password := flag.String("pass", "", "credential password for enrichment")
	csvIn := flag.String("csv", "", "inventory CSV path; when set, projects the inventory into channels.json instead of scanning the network")
	channelsOut := flag.String("out", "-", "channels.json output path (- for stdout); only used with -csv")
	siteID := flag.Int("site", 1, "siteId stamped on every channels.json entry; only used with -csv")
	mergeWith := flag.String("merge", "", "existing channels.json to merge into the result; entries with matching IPs keep their id/name and extra fields, generated streamUrl/credentials/model take precedence; only used with -csv")
	strategies := flag.String("strategies", "vendor,onvif,template", "comma-separated list of strategies to try in order (vendor, onvif, template); only used with -csv")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *csvIn != "" {
		strategySet, err := parseStrategies(*strategies)
		if err != nil {
			fmt.Fprintf(os.Stderr, "csv mode: %v\n", err)
			os.Exit(1)
		}
		if err := runCSVMode(ctx, *csvIn, *channelsOut, *siteID, *mergeWith, strategySet); err != nil {
			fmt.Fprintf(os.Stderr, "csv mode: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if *subnet == "" {
		*subnet = detectSubnet()
		if *subnet == "" {
			fmt.Fprintln(os.Stderr, "error: -subnet or -csv flag required")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "auto-detected subnet: %s\n", *subnet)
	}

	log := &slogLogger{l: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))}

	cfg := camera.DefaultDiscoveryConfig(*subnet)
	cfg.ProbeTimeout = *timeout

	if *password != "" {
		cfg.Credentials = []camera.DiscoveryCredential{
			{Username: *username, Password: *password},
		}
	}

	engine := discovery.NewEngine(log)
	devices, err := engine.Discover(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "discovery error: %v\n", err)
		os.Exit(1)
	}

	if *enrich && *password != "" {
		reg := registry.NewDefaultAdapterRegistry()
		enrichCtx, enrichCancel := context.WithTimeout(ctx, 30*time.Second)
		defer enrichCancel()
		for _, dev := range devices {
			discovery.EnrichDevice(enrichCtx, dev, reg, cfg.Credentials)
		}
	}

	slices.SortFunc(devices, func(a, b *camera.DiscoveredDevice) int {
		return strings.Compare(a.IPAddress, b.IPAddress)
	})

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(devices)
		return
	}

	fmt.Printf("\nFound %d devices on %s:\n\n", len(devices), *subnet)
	for _, dev := range devices {
		fmt.Printf("  %-16s  vendor=%-12s model=%-20s methods=%v\n",
			dev.IPAddress,
			dev.Vendor,
			dev.Model,
			dev.Methods,
		)
		if dev.Manufacturer != "" {
			fmt.Printf("  %16s  manufacturer=%s\n", "", dev.Manufacturer)
		}
		if dev.ONVIFEndpoint != "" {
			fmt.Printf("  %16s  onvif=%s\n", "", dev.ONVIFEndpoint)
		}
		if len(dev.Streams) > 0 {
			fmt.Printf("  %16s  streams=%d\n", "", len(dev.Streams))
		}
		if len(dev.OpenPorts) > 0 {
			fmt.Printf("  %16s  ports=%v\n", "", dev.OpenPorts)
		}
		fmt.Println()
	}
}

func detectSubnet() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil {
				continue
			}
			ones, _ := ipnet.Mask.Size()
			network := ipnet.IP.Mask(ipnet.Mask)
			return fmt.Sprintf("%s/%d", network.String(), ones)
		}
	}
	return ""
}

// channel matches the channels.json schema consumed downstream: a single
// stream record carrying credentials and SDK-derived RTSP URLs.
type channel struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	StreamURL string       `json:"streamUrl"`
	Username  string       `json:"username"`
	Password  string       `json:"password"`
	SiteID    int          `json:"siteId"`
	Extra     channelExtra `json:"extra"`
}

type channelExtra struct {
	Manufacturer  string `json:"manufacturer,omitempty"`
	Model         string `json:"model,omitempty"`
	IPAddress     string `json:"ip_address"`
	RTSPSub       string `json:"rtsp_sub,omitempty"`
	RTSPTransport string `json:"rtsp_transport,omitempty"`
}

// inventoryRow is one parsed row of the source CSV.
type inventoryRow struct {
	rowNum int
	manuf  string
	model  string
	ip     string
	user   string
	pass   string
}

// probeResult collects what we learned about one camera in CSV mode.
type probeResult struct {
	idx     int
	channel *channel
	source  string // "onvif", "template", or "skip"
	skip    string
}

// strategySet records which probe strategies are enabled, in the order the
// caller wants them attempted. The zero value enables nothing, which is
// rejected by parseStrategies.
type strategySet struct {
	order  []string
	vendor bool
	onvif  bool
	tpl    bool
}

func parseStrategies(spec string) (strategySet, error) {
	parts := strings.Split(spec, ",")
	out := strategySet{}
	for _, raw := range parts {
		name := strings.TrimSpace(strings.ToLower(raw))
		if name == "" {
			continue
		}
		switch name {
		case "vendor":
			out.vendor = true
		case "onvif":
			out.onvif = true
		case "template":
			out.tpl = true
		default:
			return out, fmt.Errorf("unknown strategy %q (want vendor|onvif|template)", name)
		}
		out.order = append(out.order, name)
	}
	if len(out.order) == 0 {
		return out, fmt.Errorf("empty strategies list")
	}
	return out, nil
}

// runCSVMode reads the inventory CSV at csvPath, probes every camera using
// the strategies in strategies (in order), and writes the resulting
// channels.json to outPath ("-" for stdout). Available strategies:
//
//   - vendor:   call the vendor-specific SDK adapter (Hikvision ISAPI,
//     Dahua CGI, Axis VAPIX, Vivotek CGI) with the CSV credentials.
//   - onvif:    call the ONVIF adapter with the CSV credentials.
//   - template: project the row through the SDK's static RTSP template
//     registry. Network-free; only depends on knowing the vendor.
//
// When mergeWith is non-empty, the named existing channels.json is loaded
// and merged into the result: matching IPs keep their original id/name and
// any extra fields the existing file has but the generated record lacks,
// while generated streamUrl / credentials / model take precedence.
//
// Rows where every requested strategy fails are reported on stderr and
// skipped from the output.
func runCSVMode(ctx context.Context, csvPath, outPath string, siteID int, mergeWith string, strategies strategySet) error {
	rows, cols, err := readInventoryCSV(csvPath)
	if err != nil {
		return err
	}

	inputs := parseInventoryRows(rows, cols)
	if len(inputs) == 0 {
		return fmt.Errorf("csv has no data rows")
	}

	results := probeInventory(ctx, inputs, strategies)

	var generated []channel
	var skipped []string
	for _, res := range results {
		if res.channel != nil {
			res.channel.SiteID = siteID
			generated = append(generated, *res.channel)
		}
		if res.skip != "" {
			skipped = append(skipped, res.skip)
		}
	}

	sort.Slice(generated, func(i, j int) bool { return generated[i].ID < generated[j].ID })

	payload := any(generated)
	mergedAdded := 0
	if mergeWith != "" {
		mergedChannels, added, mergeErr := mergeWithExisting(generated, mergeWith)
		if mergeErr != nil {
			return mergeErr
		}
		payload = mergedChannels
		mergedAdded = added
	}

	out := os.Stdout
	if outPath != "-" {
		out, err = os.Create(outPath)
		if err != nil {
			return fmt.Errorf("create output: %w", err)
		}
		defer func() { _ = out.Close() }()
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return fmt.Errorf("encode channels: %w", err)
	}

	if len(skipped) > 0 {
		fmt.Fprintf(os.Stderr, "\nskipped %d rows:\n", len(skipped))
		for _, s := range skipped {
			fmt.Fprintf(os.Stderr, "  %s\n", s)
		}
	}
	fmt.Fprintf(os.Stderr, "\nwrote %d channels to %s\n", len(generated)+mergedAdded, outPath)
	if mergedAdded > 0 {
		fmt.Fprintf(os.Stderr, "  (%d generated, %d carried from %s)\n", len(generated), mergedAdded, mergeWith)
	}
	return nil
}

// mergeWithExisting unions generated channels with the channels.json at
// existingPath. Entries are joined by IP address (extra.ip_address). For
// matching IPs the generated record's stream URL / credentials / model take
// precedence, but the original id, name, and any non-zero extra-field
// values from the existing record (rtsp_sub, rtsp_transport, etc.) that
// the generated record left empty are preserved. Existing entries whose
// IP does not appear in the generated set are appended unchanged.
//
// Returns the merged channel slice and the count of entries that came
// from existingPath but were not in the generated slice.
func mergeWithExisting(generated []channel, existingPath string) ([]channel, int, error) {
	data, err := os.ReadFile(existingPath)
	if err != nil {
		return nil, 0, fmt.Errorf("read merge file: %w", err)
	}
	var existing []channel
	if err = json.Unmarshal(data, &existing); err != nil {
		return nil, 0, fmt.Errorf("parse merge file: %w", err)
	}

	existingByIP := make(map[string]channel, len(existing))
	for _, e := range existing {
		if e.Extra.IPAddress != "" {
			existingByIP[e.Extra.IPAddress] = e
		}
	}

	merged := make([]channel, 0, len(generated)+len(existing))
	usedExisting := make(map[string]bool, len(existingByIP))

	for _, g := range generated {
		if e, ok := existingByIP[g.Extra.IPAddress]; ok {
			// Preserve id and name from the existing record so any
			// downstream config that references them keeps working.
			if e.ID != "" {
				g.ID = e.ID
			}
			if e.Name != "" {
				g.Name = e.Name
			}
			// Fill any extra-field gaps from the existing record.
			if g.Extra.RTSPSub == "" && e.Extra.RTSPSub != "" {
				g.Extra.RTSPSub = e.Extra.RTSPSub
			}
			if g.Extra.RTSPTransport == "" && e.Extra.RTSPTransport != "" {
				g.Extra.RTSPTransport = e.Extra.RTSPTransport
			}
			usedExisting[g.Extra.IPAddress] = true
		}
		merged = append(merged, g)
	}

	added := 0
	for _, e := range existing {
		if e.Extra.IPAddress == "" || usedExisting[e.Extra.IPAddress] {
			continue
		}
		merged = append(merged, e)
		added++
	}

	sort.Slice(merged, func(i, j int) bool { return merged[i].ID < merged[j].ID })
	return merged, added, nil
}

// readInventoryCSV opens csvPath and returns the parsed rows plus a header
// index map.
func readInventoryCSV(csvPath string) ([][]string, map[string]int, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open csv: %w", err)
	}
	defer func() { _ = f.Close() }()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1 // tolerate ragged trailing columns
	rows, err := r.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("parse csv: %w", err)
	}
	if len(rows) < 2 {
		return nil, nil, fmt.Errorf("csv has no data rows")
	}

	cols := indexCSVHeader(rows[0])
	if _, ok := cols["Camera Name"]; !ok {
		return nil, nil, fmt.Errorf("csv missing 'Camera Name' column")
	}
	if _, ok := cols["IP"]; !ok {
		return nil, nil, fmt.Errorf("csv missing 'IP' column")
	}
	return rows, cols, nil
}

// parseInventoryRows turns the raw CSV rows into typed inventoryRow values,
// silently dropping rows that have no IP.
func parseInventoryRows(rows [][]string, cols map[string]int) []inventoryRow {
	cManuf := cols["Camera Name"]
	cIP := cols["IP"]
	cModel, hasModel := cols["Model"]
	cUser, hasUser := cols["User"]
	cPass, hasPass := cols["Password"]

	var inputs []inventoryRow
	for i, row := range rows[1:] {
		if len(row) <= cIP {
			continue
		}
		ip := strings.TrimSpace(row[cIP])
		if ip == "" {
			continue
		}
		in := inventoryRow{
			rowNum: i + 2,
			manuf:  strings.TrimSpace(row[cManuf]),
			ip:     ip,
		}
		if hasModel && cModel < len(row) {
			in.model = strings.TrimSpace(row[cModel])
		}
		if hasUser && cUser < len(row) {
			in.user = strings.TrimSpace(row[cUser])
		}
		if hasPass && cPass < len(row) {
			in.pass = strings.TrimSpace(row[cPass])
		}
		inputs = append(inputs, in)
	}
	return inputs
}

// probeInventory walks every input row in parallel (bounded concurrency),
// trying each enabled strategy in the order given. Per-camera progress is
// logged to stderr as each result lands.
func probeInventory(ctx context.Context, inputs []inventoryRow, strategies strategySet) []probeResult {
	const maxConcurrent = 6

	reg := registry.NewDefaultAdapterRegistry()
	onvifAdapter := onvif.New()
	results := make([]probeResult, len(inputs))
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup

	fmt.Fprintf(os.Stderr, "probing %d cameras (strategies: %s)\n", len(inputs), strings.Join(strategies.order, " → "))

	for i, in := range inputs {
		wg.Add(1)
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Done()
			results[i] = probeResult{idx: i, source: "skip", skip: fmt.Sprintf("%s: %v", in.ip, ctx.Err())}
			continue
		}
		go func(i int, in inventoryRow) {
			defer wg.Done()
			defer func() { <-sem }()

			ch, source, errs := buildChannelEntry(ctx, reg, onvifAdapter, in, strategies)
			res := probeResult{idx: i, channel: ch, source: source}
			if ch == nil {
				res.skip = fmt.Sprintf("%s (%s): %s", in.ip, in.manuf, joinErrors(errs))
			}
			results[i] = res
			if ch != nil {
				fmt.Fprintf(os.Stderr, "  [%-8s] %-15s %s\n", source, in.ip, in.manuf)
			} else {
				fmt.Fprintf(os.Stderr, "  [skip    ] %-15s %s — %s\n", in.ip, in.manuf, joinErrors(errs))
			}
		}(i, in)
	}
	wg.Wait()
	return results
}

func joinErrors(errs []string) string {
	if len(errs) == 0 {
		return "no enabled strategy applied"
	}
	return strings.Join(errs, "; ")
}

// resolveVendor maps the CSV manufacturer (and model, as a fallback) to a
// canonical SDK vendor type, applying the local typo normalisation first.
// Returns ("", VendorUnknown) when neither field maps to anything known.
func resolveVendor(in inventoryRow) (string, camera.VendorType) {
	canonical := camera.NormalizeVendor(preNormalizeVendor(in.manuf))
	if canonical == "" {
		canonical = camera.NormalizeVendor(preNormalizeVendor(in.model))
	}
	if canonical == "" {
		return "", camera.VendorUnknown
	}
	return canonical, camera.ResolveVendor(canonical)
}

// buildChannelEntry walks the enabled strategies in order, returning the
// first one that yields a usable channel record. When everything fails it
// returns nil plus a per-strategy error list so the caller can report why.
//
// Strategies:
//   - vendor:   call the vendor-specific SDK adapter (Hikvision ISAPI,
//     Dahua CGI, Axis VAPIX, Vivotek CGI) with the CSV credentials.
//     Skipped silently when no vendor can be inferred from the row.
//   - onvif:    call the ONVIF adapter with the CSV credentials.
//   - template: project the row through the SDK's static RTSP template
//     registry. Network-free; only depends on knowing the vendor.
func buildChannelEntry(ctx context.Context, reg *registry.AdapterRegistry, onvifAdapter camera.DeviceAdapter, in inventoryRow, strategies strategySet) (*channel, string, []string) {
	creds := camera.DeviceCredentials{Username: in.user, Password: in.pass}
	canonicalVendor, vendorType := resolveVendor(in)

	probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var errs []string

	for _, name := range strategies.order {
		switch name {
		case "vendor":
			if vendorType == camera.VendorUnknown || vendorType == camera.VendorONVIF {
				errs = append(errs, "vendor=skip(no native adapter)")
				continue
			}
			vendorAdapter := reg.Adapter(vendorType)
			if vendorAdapter == nil || vendorAdapter.Vendor() != vendorType {
				errs = append(errs, "vendor=skip(adapter missing)")
				continue
			}
			ch, err := tryAdapter(probeCtx, vendorAdapter, in, creds)
			if ch != nil {
				return ch, "vendor", nil
			}
			errs = append(errs, fmt.Sprintf("vendor=%s", err))

		case "onvif":
			ch, err := tryAdapter(probeCtx, onvifAdapter, in, creds)
			if ch != nil {
				return ch, "onvif", nil
			}
			errs = append(errs, fmt.Sprintf("onvif=%s", err))

		case "template":
			if canonicalVendor == "" {
				errs = append(errs, "template=skip(unknown vendor)")
				continue
			}
			suggestions := camera.SuggestRTSPURLs(canonicalVendor, in.ip, "", "", 1)
			if len(suggestions) == 0 {
				errs = append(errs, fmt.Sprintf("template=no templates for %q", canonicalVendor))
				continue
			}
			mainURL, subURL := pickMainSubURLs(suggestions)
			slug := slugForCamera(canonicalVendor, in.ip)
			return &channel{
				ID:        slug,
				Name:      slug,
				StreamURL: mainURL,
				Username:  in.user,
				Password:  in.pass,
				Extra: channelExtra{
					Manufacturer: in.manuf,
					Model:        in.model,
					IPAddress:    in.ip,
					RTSPSub:      subURL,
				},
			}, "template", nil
		}
	}

	return nil, "skip", errs
}

// tryAdapter calls DeviceInfo + StreamProfiles on a single adapter and, if
// it returns at least one usable stream, builds a channel record. The
// second return value is a short string describing why the adapter failed,
// which the caller surfaces to stderr.
func tryAdapter(ctx context.Context, adapter camera.DeviceAdapter, in inventoryRow, creds camera.DeviceCredentials) (*channel, string) {
	info, infoErr := adapter.DeviceInfo(ctx, in.ip, creds)
	profiles, profErr := adapter.StreamProfiles(ctx, in.ip, creds)
	switch {
	case profErr != nil:
		return nil, summarizeErr(profErr)
	case len(profiles) == 0 && infoErr != nil:
		return nil, summarizeErr(infoErr)
	case len(profiles) == 0:
		return nil, "no stream profiles returned"
	}
	mainURL, subURL := pickMainSubURLs(profiles)
	if mainURL == "" {
		return nil, "stream profile had no URI"
	}

	manuf := in.manuf
	model := in.model
	if info != nil {
		if info.Manufacturer != "" {
			manuf = info.Manufacturer
		}
		if info.Model != "" {
			model = info.Model
		}
	}
	slug := slugForManufacturer(manuf, in.ip)
	return &channel{
		ID:        slug,
		Name:      slug,
		StreamURL: mainURL,
		Username:  in.user,
		Password:  in.pass,
		Extra: channelExtra{
			Manufacturer: manuf,
			Model:        model,
			IPAddress:    in.ip,
			RTSPSub:      subURL,
		},
	}, ""
}

// summarizeErr returns a short, single-line representation of err suitable
// for the per-camera stderr log line. It strips deeply nested wrapping that
// would otherwise blow out the column layout.
func summarizeErr(err error) string {
	s := err.Error()
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[:i]
	}
	const maxLen = 120
	if len(s) > maxLen {
		s = s[:maxLen] + "…"
	}
	return s
}

// slugForManufacturer derives a stable id from a (possibly noisy)
// manufacturer string and IP, e.g. "HIKVISION Co" + 172.16.0.22 → hikvision-22.
func slugForManufacturer(manuf, ip string) string {
	clean := strings.ToLower(strings.TrimSpace(manuf))
	if clean == "" {
		return slugForCamera("cam", ip)
	}
	// First whitespace-separated token, lowercased, alphanumerics only.
	first := strings.Fields(clean)[0]
	var b strings.Builder
	for _, r := range first {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return slugForCamera("cam", ip)
	}
	return slugForCamera(b.String(), ip)
}

func indexCSVHeader(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		m[strings.TrimSpace(h)] = i
	}
	return m
}

// preNormalizeVendor fixes spelling variants in the source CSV that
// camera.NormalizeVendor does not recognize verbatim. The SDK keeps its
// canonical patterns strict; this function absorbs deployment-specific
// typos so the inventory can be processed without round-tripping fixes
// back into upstream data.
func preNormalizeVendor(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacements := map[string]string{
		"hikvison": "hikvision", // common typo in field inventories
		"i.pro":    "i-pro",
		"ipro":     "i-pro",
	}
	for from, to := range replacements {
		s = strings.ReplaceAll(s, from, to)
	}
	return s
}

// pickMainSubURLs selects the main and sub stream URLs from a list of vendor
// suggestions, returning them with embedded credentials stripped so the
// channels.json username/password fields remain the source of truth.
func pickMainSubURLs(profiles []camera.StreamProfile) (mainURL, subURL string) {
	for _, p := range profiles {
		cleaned := stripURLCredentials(p.URI)
		switch p.Label {
		case "main":
			if mainURL == "" {
				mainURL = cleaned
			}
		case "sub":
			if subURL == "" {
				subURL = cleaned
			}
		}
	}
	if mainURL == "" && len(profiles) > 0 {
		mainURL = stripURLCredentials(profiles[0].URI)
	}
	return mainURL, subURL
}

// stripURLCredentials removes the userinfo segment from rawURL. It first
// tries net/url.Parse — clean for well-formed URLs — and then falls back to
// a manual strip for URLs whose passwords contain characters (#, @, ?) that
// confuse the URL grammar parser.
func stripURLCredentials(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.User != nil {
		u.User = nil
		return u.String()
	}
	// Manual fallback: strip everything between "scheme://" and the last
	// "@" that precedes the path, which handles "#" and other unescaped
	// reserved characters inside the password.
	schemeEnd := strings.Index(rawURL, "://")
	if schemeEnd < 0 {
		return rawURL
	}
	scheme := rawURL[:schemeEnd+3]
	rest := rawURL[schemeEnd+3:]
	pathStart := strings.IndexAny(rest, "/?")
	atSearch := rest
	if pathStart >= 0 {
		atSearch = rest[:pathStart]
	}
	atIdx := strings.LastIndex(atSearch, "@")
	if atIdx < 0 {
		return rawURL
	}
	return scheme + rest[atIdx+1:]
}

func slugForCamera(vendor, ip string) string {
	parts := strings.Split(ip, ".")
	last := parts[len(parts)-1]
	return fmt.Sprintf("%s-%s", vendor, last)
}

// slogLogger adapts slog to the camera.Logger interface.
type slogLogger struct {
	l *slog.Logger
}

func (s *slogLogger) Info(msg string)                   { s.l.Info(msg) }
func (s *slogLogger) Warn(msg string)                   { s.l.Warn(msg) }
func (s *slogLogger) Error(msg string)                  { s.l.Error(msg) }
func (s *slogLogger) Infof(format string, args ...any)  { s.l.Info(fmt.Sprintf(format, args...)) }
func (s *slogLogger) Warnf(format string, args ...any)  { s.l.Warn(fmt.Sprintf(format, args...)) }
func (s *slogLogger) Errorf(format string, args ...any) { s.l.Error(fmt.Sprintf(format, args...)) }
func (s *slogLogger) WithField(key, value string) camera.Logger {
	return &slogLogger{l: s.l.With(key, value)}
}

func (s *slogLogger) WithError(err error) camera.Logger {
	return &slogLogger{l: s.l.With("error", err)}
}
