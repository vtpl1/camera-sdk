# camera-sdk

Go SDK for discovering and managing IP cameras. Provides a unified interface across multiple vendor protocols with network discovery, video encoder configuration, imaging settings, PTZ control, and device lifecycle management.

## Supported Vendor Adapters

| Vendor | Protocol | Auth |
|--------|----------|------|
| **ONVIF** (generic) | SOAP / WS-Security | WS-UsernameToken, HTTP Digest, Basic |
| **Hikvision** | ISAPI REST/XML | HTTP Basic |
| **Dahua** / Amcrest | CGI key-value | HTTP Basic |
| **Reolink** | JSON RPC | Token-based login |
| **Axis** | VAPIX CGI | HTTP Basic |
| **Vivotek** | VAPIX-like CGI | HTTP Digest |

## RTSP URL Templates

The SDK includes a built-in RTSP URL template database covering 20 vendors. Use it to generate candidate RTSP URLs without connecting to the camera first.

| Vendor | Auth | Notes |
|--------|------|-------|
| Hikvision | Digest | `/Streaming/Channels/{ch}01`, legacy `/h264/` paths |
| Dahua / Amcrest | Digest | `/cam/realmonitor?channel={ch}&subtype=N` |
| Reolink | Basic | `/Preview_{ch:02d}_main` |
| Axis | Digest | `/axis-media/media.amp` with codec query params |
| Vivotek | Digest | `/live.sdp`, `/live2.sdp` |
| Uniview / UNV | Digest | IPC `/media/videoN`, NVR `/unicast/cN/sN/live` |
| Hanwha / Wisenet | Digest | `/profile1/media.smp` |
| Bosch | Digest | `/?inst=N` with H.264/H.265 query params |
| Pelco | Digest | `/stream1`, `/stream2` |
| TP-Link / Tapo | Basic | `/stream1`, `/stream2` |
| Verkada | Basic | Port 8554, `/high`, `/standard` |
| GeoVision | Basic | Port 8554, `/CH001.sdp` |
| ACTi | Basic | Port 7070 |
| Milesight | Digest | `//main`, `//sub` (double slash required) |
| XMEye / Xiongmai | In-URL | Credentials embedded in path |
| Foscam | Basic | `/videoMain`, `/videoSub` |
| Wyze | Basic | Requires beta RTSP firmware |
| i-PRO / Panasonic | Digest | `/MediaInput/stream_N`, legacy Panasonic paths |

### RTSP API

```go
// Suggest candidate RTSP URLs for a camera.
profiles := camera.SuggestRTSPURLs("hikvision", "192.168.1.100", "admin", "pass123", 1)
for _, p := range profiles {
    fmt.Printf("%-20s %s\n", p.Label, p.URI)
}
// hikvision_main         rtsp://admin:pass123@192.168.1.100:554/Streaming/Channels/101
// hikvision_sub          rtsp://admin:pass123@192.168.1.100:554/Streaming/Channels/102
// hikvision_third        rtsp://admin:pass123@192.168.1.100:554/Streaming/Channels/103
// hikvision_main-legacy  rtsp://admin:pass123@192.168.1.100:554/h264/ch1/main/av_stream
// hikvision_sub-legacy   rtsp://admin:pass123@192.168.1.100:554/h264/ch1/sub/av_stream

// Look up vendor metadata (auth method, default user, notes).
info := camera.LookupRTSPVendor("dahua")
fmt.Println(info.Auth, info.DefaultUser, info.Notes)

// Also accepts raw manufacturer strings.
info = camera.LookupRTSPVendor("Hangzhou Hikvision")

// List all vendors with known templates.
vendors := camera.ListRTSPVendors()
```

## Packages

```
camera/       Core domain models, interfaces, error classification, vendor OUI lookup,
              RTSP URL template registry
discovery/    Network discovery engine (WS-Discovery, SSDP, port scan, RTSP probe)
onvif/        ONVIF SOAP/WS-Security adapter
hikvision/    Hikvision ISAPI adapter
dahua/        Dahua/Amcrest CGI adapter
reolink/      Reolink JSON RPC adapter
axis/         Axis VAPIX adapter
vivotek/      Vivotek CGI + HTTP Digest adapter
registry/     Adapter registry with automatic vendor selection
devicectl/    High-level device control service with credential caching
cmd/discover/ CLI tool for network camera discovery
```

## Installation

```bash
go get github.com/vtpl1/camera-sdk@latest
```

## Quick Start

### Discover cameras on a subnet

```go
package main

import (
    "context"
    "fmt"
    "time"

    "github.com/vtpl1/camera-sdk/camera"
    "github.com/vtpl1/camera-sdk/discovery"
)

func main() {
    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()

    engine := discovery.NewEngine(camera.NopLogger())
    cfg := camera.DefaultDiscoveryConfig("192.168.1.0/24")

    devices, _ := engine.Discover(ctx, cfg)
    for _, dev := range devices {
        fmt.Printf("%s  vendor=%s  model=%s\n", dev.IPAddress, dev.Vendor, dev.Model)
    }
}
```

### Control a camera via the unified adapter interface

```go
package main

import (
    "context"
    "fmt"

    "github.com/vtpl1/camera-sdk/camera"
    "github.com/vtpl1/camera-sdk/hikvision"
)

func main() {
    ctx := context.Background()
    adapter := hikvision.New()
    creds := camera.DeviceCredentials{Username: "admin", Password: "password"}

    // Get device info.
    info, _ := adapter.DeviceInfo(ctx, "192.168.1.100", creds)
    fmt.Printf("Model: %s  Firmware: %s\n", info.Model, info.Firmware)

    // Get stream profiles.
    streams, _ := adapter.StreamProfiles(ctx, "192.168.1.100", creds)
    for _, s := range streams {
        fmt.Printf("  %s: %s\n", s.Label, s.URI)
    }

    // PTZ control.
    _ = adapter.ContinuousMove(ctx, "192.168.1.100", creds, 0.5, 0.0, 0.0) // pan right
    _ = adapter.StopPTZ(ctx, "192.168.1.100", creds)
}
```

### Use devicectl for vendor-agnostic operations with credential caching

```go
reg := registry.NewDefaultAdapterRegistry()
svc := devicectl.NewService(reg, myResolver, camera.NopLogger())

// Operations auto-select the correct vendor adapter and cache credentials.
streams, _ := svc.Streams(ctx, cameraID)
_ = svc.PTZMove(ctx, cameraID, 0.5, 0.0, 0.0)
_ = svc.SetImaging(ctx, cameraID, &camera.ImagingSettings{Brightness: 60})
```

## DeviceAdapter Interface

All vendor adapters implement `camera.DeviceAdapter`:

```go
type DeviceAdapter interface {
    Vendor() VendorType
    DeviceInfo(ctx, addr, creds) (*DeviceInfo, error)
    StreamProfiles(ctx, addr, creds) ([]StreamProfile, error)
    VideoEncoderConfig(ctx, addr, creds, profileID) (*VideoEncoderConfig, error)
    SetVideoEncoderConfig(ctx, addr, creds, profileID, cfg) error
    NetworkConfig(ctx, addr, creds) (*NetworkConfig, error)
    SetNetworkConfig(ctx, addr, creds, cfg) error
    ImagingSettings(ctx, addr, creds) (*ImagingSettings, error)
    SetImagingSettings(ctx, addr, creds, settings) error
    ContinuousMove(ctx, addr, creds, pan, tilt, zoom) error
    StopPTZ(ctx, addr, creds) error
    ListPresets(ctx, addr, creds) ([]PTZPreset, error)
    GotoPreset(ctx, addr, creds, presetID) error
    SystemTime(ctx, addr, creds) (time.Time, error)
    SetSystemTime(ctx, addr, creds, t) error
    Reboot(ctx, addr, creds) error
}
```

## Discovery CLI

```bash
# Build and run.
go run ./cmd/discover -subnet 192.168.1.0/24

# With enrichment (queries device info and streams).
go run ./cmd/discover -subnet 192.168.1.0/24 -enrich -user admin -pass secret

# JSON output.
go run ./cmd/discover -subnet 192.168.1.0/24 -json
```

## Development

```bash
make build        # Build all packages and CLI
make lint         # Run golangci-lint (via go tool)
make test         # Run tests with race detector
make test-cover   # Run tests with coverage report
make fmt          # Format code with gofumpt and goimports
make clean        # Remove build artifacts
```

## Requirements

- Go 1.26+

## License

[MIT](LICENSE)
