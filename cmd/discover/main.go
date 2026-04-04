// Command discover scans a network subnet for IP cameras using multiple
// discovery methods (ONVIF WS-Discovery, SSDP, port scan, RTSP probe).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/discovery"
	"github.com/vtpl1/camera-sdk/registry"
)

func main() {
	subnet := flag.String("subnet", "", "CIDR subnet to scan (e.g. 192.168.1.0/24)")
	timeout := flag.Duration("timeout", 3*time.Second, "probe timeout")
	jsonOut := flag.Bool("json", false, "output as JSON")
	enrich := flag.Bool("enrich", false, "enrich devices with device info and stream profiles")
	username := flag.String("user", "admin", "credential username for enrichment")
	password := flag.String("pass", "", "credential password for enrichment")
	flag.Parse()

	if *subnet == "" {
		*subnet = detectSubnet()
		if *subnet == "" {
			fmt.Fprintln(os.Stderr, "error: -subnet flag required (e.g. -subnet 192.168.1.0/24)")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "auto-detected subnet: %s\n", *subnet)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-done
		cancel()
	}()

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
