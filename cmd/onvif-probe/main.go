// Command onvif-probe is a one-camera diagnostic for the ONVIF adapter:
// it calls DeviceInfo, GetCapabilities (via discoverMediaServiceURLs by
// proxy), and StreamProfiles, and prints exactly what the SDK saw at
// each step. Used to diagnose why the bulk csv-mode probe reports
// "no stream profiles returned" for cameras that respond fine to a
// hand-crafted curl probe.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/vtpl1/camera-sdk/camera"
	"github.com/vtpl1/camera-sdk/onvif"
)

func main() {
	addr := flag.String("addr", "", "host or host:port")
	user := flag.String("user", "admin", "ONVIF username")
	pass := flag.String("pass", "", "ONVIF password")
	timeout := flag.Duration("timeout", 25*time.Second, "per-call timeout")
	flag.Parse()

	if *addr == "" || *pass == "" {
		fmt.Fprintln(os.Stderr, "usage: onvif-probe -addr HOST -user U -pass P")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	creds := camera.DeviceCredentials{Username: *user, Password: *pass}
	adapter := onvif.New()

	fmt.Printf("=== DeviceInfo(%s) ===\n", *addr)
	info, err := adapter.DeviceInfo(ctx, *addr, creds)
	fmt.Printf("err     : %v\n", err)
	if info != nil {
		fmt.Printf("manuf   : %s\n", info.Manufacturer)
		fmt.Printf("model   : %s\n", info.Model)
		fmt.Printf("firmware: %s\n", info.Firmware)
		fmt.Printf("serial  : %s\n", info.SerialNumber)
	}

	fmt.Printf("\n=== StreamProfiles(%s) ===\n", *addr)
	profiles, err := adapter.StreamProfiles(ctx, *addr, creds)
	fmt.Printf("err     : %v\n", err)
	fmt.Printf("count   : %d\n", len(profiles))
	for i, p := range profiles {
		fmt.Printf("  [%d] id=%s label=%s uri=%s\n", i, p.ID, p.Label, p.URI)
	}
}
