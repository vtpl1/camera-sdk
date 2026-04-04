# Go Coding Style Guide

**Based on**: pion/webrtc patterns, Google Go Style Guide, Effective Go, Go Code Review Comments, and modern Go (1.22–1.26) idioms.

**Go version target**: 1.26+

---

## Table of Contents

1. [Guiding Principles](#1-guiding-principles)
2. [Project Structure](#2-project-structure)
3. [Naming Conventions](#3-naming-conventions)
4. [Error Handling](#4-error-handling)
5. [Enum Patterns](#5-enum-patterns)
6. [Constructor & Configuration Patterns](#6-constructor--configuration-patterns)
7. [Interface Design](#7-interface-design)
8. [Concurrency](#8-concurrency)
9. [Modern Go Idioms (1.22–1.26)](#9-modern-go-idioms-122126)
10. [Testing](#10-testing)
11. [Documentation & Comments](#11-documentation--comments)
12. [Code Organization Within Files](#12-code-organization-within-files)
13. [Logging](#13-logging)
14. [Build Tags & Platform Support](#14-build-tags--platform-support)
15. [Linting](#15-linting)
16. [Anti-Patterns](#16-anti-patterns)

---

## 1. Guiding Principles

In order of priority:

1. **Clarity** — purpose and rationale are evident to readers
2. **Simplicity** — accomplish goals in the simplest way
3. **Concision** — high signal-to-noise ratio
4. **Maintainability** — easy to modify over time
5. **Consistency** — aligns with broader codebase conventions

---

## 2. Project Structure

### Directory Layout (Clean Architecture / DDD)

```
cmd/<service>/main.go              -- Service entry points (thin)
internal/domain/<domain>/          -- Domain models, enums, repository interfaces (pure Go, no deps)
internal/service/<domain>/         -- Business logic, use-case orchestration
internal/adapter/<system>/         -- External system implementations (postgres, redis, nats, etc.)
internal/transport/http/           -- HTTP handlers + middleware
internal/transport/grpc/           -- gRPC server implementations
internal/transport/ws/             -- WebSocket handlers
pkg/                               -- Shared utilities (errors, observability, pagination, security)
api/proto/<domain>/v1/             -- Protobuf definitions
migrations/                        -- Database migrations
deploy/                            -- Docker, Helm, K8s manifests
```

### Package Design Rules

- A package provides a **single, coherent** piece of functionality
- Use `internal/` to prevent external imports of implementation details
- Keep `package main` thin — move logic to importable packages
- Keep import paths shallow — favor flat hierarchies (1–2 levels)
- **Never** create generic packages: `util`, `helper`, `common`, `base`, `misc`
- Create a directory only when you need a new package, not for tidiness

### Tool Directives (Go 1.24+)

Declare tool dependencies in `go.mod` instead of the old `tools.go` blank-import hack:

```go
// go.mod
tool (
    golang.org/x/tools/cmd/stringer
    github.com/sqlc-dev/sqlc
    google.golang.org/protobuf/cmd/protoc-gen-go
)
```

---

## 3. Naming Conventions

### Packages

- Lowercase only, single words preferred: `http`, `json`, `alarm`
- No underscores, no mixedCaps
- Package name becomes part of the qualified identifier — **do not repeat it**:

```go
// Good
alarm.New()        // not alarm.NewAlarm()
camera.Config{}    // not camera.CameraConfig{}

// Bad
chubby.ChubbyFile  // redundant prefix
```

### Types

- Exported: `PeerConnection`, `DataChannel`, `ICETransport`
- Unexported: `trackBinding`, `peekedPacket`, `trackStreams`

### Interfaces

- Single-method interfaces use `-er` suffix: `Reader`, `Writer`, `Closer`
- Domain interfaces use descriptive names: `TrackLocal`, `TrackRemote`, `TrackLocalWriter`
- **Define interfaces in the consuming package**, not the implementing package
- Do not define interfaces before you have a realistic usage example

### Functions & Methods

- Constructors: `New()` or `NewXxx()`
- Setters: `SetCodecPreferences()`, `setReceiver()`
- Getters: **No `Get` prefix** — use `Name()` not `GetName()`, `Transport()` not `GetTransport()`
- Use `Compute` or `Fetch` to signal an expensive operation

### Method Receivers

- One or two letter abbreviation: `c` for `Client`, `pc` for `PeerConnection`
- Be consistent across all methods of a type
- **Never** use `this`, `self`, or `me`

### Variables

- Name length proportional to scope:
  - Short-lived: `c`, `i`, `r`, `buf`, `mu`
  - Broader scope: `userCount`, `requestTimeout`
- Do not encode type info: `users` not `userSlice`

### Constants

- `MixedCaps` — **never** `SCREAMING_SNAKE_CASE`:

```go
// Good
const MaxPacketSize = 512
const maxRetries = 3

// Bad
const MAX_PACKET_SIZE = 512
```

### Initialisms / Acronyms

All letters share the same case:

```go
// Correct
ServeHTTP, appID, xmlHTTPRequest, URLPony, XMLAPI

// Wrong
ServeHttp, appId, XmlApi, Url
```

### Error Variables

- Exported sentinel errors: `Err` prefix — `ErrNotFound`, `ErrTimeout`
- Unexported sentinel errors: `err` prefix — `errSCTPNotEstablished`, `errDetachNotEnabled`
- Error types: `Error` suffix — `PathError`, `ValidationError`, `TypeError`
- Error strings: **not capitalized**, **no trailing punctuation**:

```go
fmt.Errorf("reading config: %w", err)   // good
fmt.Errorf("Reading config.")            // bad
```

---

## 4. Error Handling

### Core Rules

1. **Never discard errors** — `result, _ := doSomething()` is almost always wrong
2. **Handle or return** — never both log and return the same error
3. **Indent error handling**, keep the happy path unindented:

```go
// Good
result, err := doSomething()
if err != nil {
    return fmt.Errorf("doing something: %w", err)
}
// use result

// Bad
if err == nil {
    // happy path
} else {
    return err
}
```

### Error Wrapping

```go
// Wrap with context using %w
return fmt.Errorf("reading config file: %w", err)

// Check sentinel errors
if errors.Is(err, ErrNotFound) { ... }

// Extract typed errors (Go <1.26)
var valErr *ValidationError
if errors.As(err, &valErr) { ... }

// Extract typed errors (Go 1.26+) — prefer this
if valErr, ok := errors.AsType[*ValidationError](err); ok { ... }
```

### Sentinel vs Typed Errors

```go
// Sentinel — for well-known conditions callers match against
var ErrNotFound = errors.New("not found")

// Typed — when callers need structured data
type ValidationError struct {
    Field   string
    Message string
}
func (e *ValidationError) Error() string {
    return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Message)
}
func (e *ValidationError) Unwrap() error { return e.Err }
```

### Domain Error Wrappers (pion pattern)

```go
// pkg/rtcerr/errors.go
type TypeError struct {
    Err error
}
func (e *TypeError) Error() string   { return fmt.Sprintf("TypeError: %v", e.Err) }
func (e *TypeError) Unwrap() error   { return e.Err }

// Usage
return &rtcerr.TypeError{Err: ErrStringSizeLimit}
```

### Do Not Panic

- Never `panic` for normal error handling
- Never `log.Fatal` in library code
- Reserve `panic` for truly unrecoverable programmer errors (e.g., invalid regex in `init()`)

---

## 5. Enum Patterns

### Standard Enum (pion pattern)

```go
// Type definition with int backing
type BundlePolicy int

// Constants using iota — zero value is always Unknown
const (
    BundlePolicyUnknown BundlePolicy = iota
    BundlePolicyBalanced
    BundlePolicyMaxCompat
    BundlePolicyMaxBundle
)

// String constants for conversion (avoids magic strings, satisfies linters)
const (
    bundlePolicyBalancedStr  = "balanced"
    bundlePolicyMaxCompatStr = "max-compat"
    bundlePolicyMaxBundleStr = "max-bundle"
)

// Stringer
func (t BundlePolicy) String() string {
    switch t {
    case BundlePolicyBalanced:
        return bundlePolicyBalancedStr
    case BundlePolicyMaxCompat:
        return bundlePolicyMaxCompatStr
    case BundlePolicyMaxBundle:
        return bundlePolicyMaxBundleStr
    default:
        return ErrUnknownType.Error()
    }
}

// Parser
func newBundlePolicy(raw string) BundlePolicy {
    switch raw {
    case bundlePolicyBalancedStr:
        return BundlePolicyBalanced
    // ...
    default:
        return BundlePolicyUnknown
    }
}

// JSON marshaling
func (t BundlePolicy) MarshalJSON() ([]byte, error) {
    return json.Marshal(t.String())
}

func (t *BundlePolicy) UnmarshalJSON(b []byte) error {
    var val string
    if err := json.Unmarshal(b, &val); err != nil {
        return err
    }
    *t = newBundlePolicy(val)
    return nil
}
```

### String Enum Alternative (project convention)

For domain enums with string backing:

```go
type InspectionStatus string

const (
    InspectionStatusPending    InspectionStatus = "pending"
    InspectionStatusProcessing InspectionStatus = "processing"
    InspectionStatusCompleted  InspectionStatus = "completed"
)
```

### Cross-Layer Conversion

```go
func newICETransportStateFromICE(i ice.ConnectionState) ICETransportState {
    switch i {
    case ice.ConnectionStateNew:
        return ICETransportStateNew
    default:
        return ICETransportStateUnknown
    }
}

func (c ICETransportState) toICE() ice.ConnectionState {
    switch c {
    case ICETransportStateNew:
        return ice.ConnectionStateNew
    // ...
    }
}
```

---

## 6. Constructor & Configuration Patterns

### Simple Constructor

```go
func NewCertificate(key crypto.PrivateKey, tpl x509.Certificate) (*Certificate, error) {
    if len(tpl.Subject.CommonName) > 65535 {
        return nil, &rtcerr.TypeError{Err: ErrStringSizeLimit}
    }
    return &Certificate{
        privateKey: key,
        x509Cert:   tpl,
        statsID:    fmt.Sprintf("certificate-%d", time.Now().UnixNano()),
    }, nil
}
```

### Functional Options Pattern

```go
type API struct {
    mediaEngine   *MediaEngine
    settingEngine *SettingEngine
    interceptor   interceptor.Interceptor
}

func NewAPI(options ...func(*API)) *API {
    api := &API{
        interceptor:   &interceptor.NoOp{},
        settingEngine: &SettingEngine{},
    }
    for _, o := range options {
        o(api)
    }
    if api.settingEngine.LoggerFactory == nil {
        api.settingEngine.LoggerFactory = logging.NewDefaultLoggerFactory()
    }
    return api
}

// Option functions
func WithMediaEngine(m *MediaEngine) func(*API) {
    return func(a *API) { a.mediaEngine = m }
}

func WithSettingEngine(s SettingEngine) func(*API) {
    return func(a *API) { a.settingEngine = &s }
}

// Usage
api := NewAPI(
    WithSettingEngine(s),
    WithMediaEngine(mediaEngine),
)
```

### Struct-Based Configuration

```go
type Configuration struct {
    ICEServers           []ICEServer        `json:"iceServers,omitempty"`
    ICETransportPolicy   ICETransportPolicy `json:"iceTransportPolicy,omitempty"`
    BundlePolicy         BundlePolicy       `json:"bundlePolicy,omitempty"`
    Certificates         []Certificate      `json:"certificates,omitempty"`
    ICECandidatePoolSize uint8              `json:"iceCandidatePoolSize,omitempty"`
}
```

### Optional Fields with Pointers

Use `*type` to distinguish "not set" from "set to zero":

```go
type DataChannelInit struct {
    Ordered           *bool   `json:"ordered,omitempty"`
    MaxPacketLifeTime *uint16 `json:"maxPacketLifeTime,omitempty"`
    MaxRetransmits    *uint16 `json:"maxRetransmits,omitempty"`
    Protocol          *string `json:"protocol,omitempty"`
    Negotiated        *bool   `json:"negotiated,omitempty"`
}
```

### JSON Tags (Go 1.24+)

Use `omitzero` for struct-typed fields instead of `omitempty`:

```go
type Event struct {
    ID        string    `json:"id"`
    CreatedAt time.Time `json:"created_at,omitzero"`
    Metadata  Metadata  `json:"metadata,omitzero"`
}
```

---

## 7. Interface Design

### Key Rules

- Define interfaces **where they are consumed**, not where they are implemented
- Keep interfaces small — prefer single-method interfaces
- Accept interfaces, return concrete types

### Repository Interface Pattern

```go
// internal/domain/camera/repository.go — defines the contract
type Repository interface {
    Get(ctx context.Context, id uuid.UUID) (*Camera, error)
    List(ctx context.Context, filter Filter) ([]*Camera, error)
    Create(ctx context.Context, cam *Camera) error
    Update(ctx context.Context, cam *Camera) error
    Delete(ctx context.Context, id uuid.UUID) error
}

// internal/adapter/postgres/camera.go — implements it
type CameraRepo struct {
    db *sql.DB
}
func (r *CameraRepo) Get(ctx context.Context, id uuid.UUID) (*Camera, error) { ... }
```

### Service Injection

```go
type InspectionService struct {
    repo   inspection.Repository
    nats   *nats.Conn
    logger logging.LeveledLogger
}

func NewInspectionService(repo inspection.Repository, nc *nats.Conn, log logging.LeveledLogger) *InspectionService {
    return &InspectionService{repo: repo, nats: nc, logger: log}
}
```

---

## 8. Concurrency

### Mutex Patterns (pion convention)

```go
type PeerConnection struct {
    mu       sync.RWMutex
    isClosed *atomic.Bool
    state    atomic.Value // stores PeerConnectionState
}

// Read lock for getters
func (pc *PeerConnection) ConnectionState() PeerConnectionState {
    pc.mu.RLock()
    defer pc.mu.RUnlock()
    return pc.connectionState
}

// Write lock for mutations
func (pc *PeerConnection) setConnectionState(state PeerConnectionState) {
    pc.mu.Lock()
    defer pc.mu.Unlock()
    pc.connectionState = state
}
```

### Atomic Types

Use typed atomics (Go 1.19+) instead of raw `atomic.AddInt32`:

```go
var isClosed atomic.Bool
isClosed.Store(true)
if isClosed.Load() { return }

var state atomic.Value
state.Store(StateConnected)
current := state.Load().(ConnectionState)
```

### WaitGroup.Go (Go 1.25+)

```go
// Old pattern
var wg sync.WaitGroup
wg.Add(1)
go func() {
    defer wg.Done()
    process(item)
}()
wg.Wait()

// Modern (Go 1.25+)
var wg sync.WaitGroup
wg.Go(func() { process(item) })
wg.Wait()
```

### Context Rules

- Accept `context.Context` as the **first parameter**
- Never store Context in a struct
- Use `context.Background()` only at top-level / non-request scope

```go
func (s *Service) Process(ctx context.Context, id string) error { ... }
```

### Goroutine Lifecycle

- Always ensure goroutines can terminate
- Use `ctx.Done()` or channel close for signaling
- Prefer synchronous functions — let callers add concurrency

```go
func process(ctx context.Context, ch <-chan Item) {
    for {
        select {
        case item, ok := <-ch:
            if !ok {
                return
            }
            handle(item)
        case <-ctx.Done():
            return
        }
    }
}
```

### Use `errgroup` for Parallel Work

```go
g, ctx := errgroup.WithContext(ctx)
for _, item := range items {
    g.Go(func() error {
        return process(ctx, item)
    })
}
if err := g.Wait(); err != nil {
    return err
}
```

### Graceful Shutdown (Service Entrypoints)

Every `cmd/<service>/main.go` **must** terminate cleanly on `SIGINT` / `SIGTERM`. A process that exits without draining connections, flushing buffers, or closing stores leaks resources and risks data loss.

#### Required Pattern

```go
func main() {
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    // --- Initialize resources with defer cleanup ---
    db, _ := sql.Open(...)
    defer db.Close()

    nc, _ := nats.Connect(...)
    defer nc.Close()

    // --- Start servers in goroutines ---
    mux := http.NewServeMux()
    mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
        w.Write([]byte("ok"))
    })
    mux.Handle("/metrics", promhttp.Handler())

    httpAddr := getEnv("VMS_HTTP_ADDR", ":8080")
    srv := &http.Server{Addr: httpAddr, Handler: mux}

    go func() {
        log.Infof("service listening on %s", httpAddr)
        if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
            log.WithError(err).Fatal("server failed")
        }
    }()

    // For gRPC servers:
    // go func() { grpcSrv.Serve(lis) }()

    // --- Block until signal ---
    done := make(chan os.Signal, 1)
    signal.Notify(done, os.Interrupt, syscall.SIGTERM)
    <-done

    // --- Graceful shutdown ---
    log.Info("shutting down...")
    cancel() // propagate cancellation to all goroutines

    shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer shutdownCancel()

    // grpcSrv.GracefulStop() // drain in-flight RPCs
    srv.Shutdown(shutdownCtx) // drain in-flight HTTP requests

    log.Info("service stopped")
}
```

#### Rules

1. **Always use `signal.Notify`** with both `os.Interrupt` (SIGINT / Ctrl-C) and `syscall.SIGTERM` (container orchestrator stop)
2. **Never call bare `http.ListenAndServe()`** in a goroutine — always create an `*http.Server` and call `srv.Shutdown(ctx)` on exit
3. **Combine health + metrics** into a single `http.Server` unless ports must differ
4. **Close every resource you open** — use `defer` for DB, NATS, Redis, S3 clients immediately after creation
5. **Use `context.WithCancel`** at the top of `main()` and pass `ctx` to long-running goroutines so `cancel()` stops them all
6. **Set a shutdown timeout** (30 s recommended) — prevents indefinite hangs on stuck connections
7. **For gRPC servers** call `grpcSrv.GracefulStop()` before HTTP shutdown — it drains in-flight RPCs
8. **For component services** (recording, analytics, relay) that hold state, call their `Stop()` / `Shutdown()` method with a timeout via `defer`

#### Anti-Patterns

```go
// BAD: bare ListenAndServe — no way to shut down
go http.ListenAndServe(":9100", mux)

// BAD: unused shutdown context
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
_ = ctx  // never passed to Shutdown!

// BAD: log.Fatal in library code (exits without cleanup)
log.Fatal(http.ListenAndServe(":8080", mux))

// BAD: no signal handling at all (SIGTERM kills immediately)
select {} // blocks forever
```

---

## 9. Modern Go Idioms (1.22–1.26)

### Range Over Integers (Go 1.22+)

```go
// Old
for i := 0; i < n; i++ { ... }

// Modern
for i := range n { ... }

// When index not needed
for range n { doWork() }
```

### No More Loop Variable Copy (Go 1.22+)

```go
// Old — required rebinding
for _, v := range items {
    v := v  // REMOVE THIS
    go func() { use(v) }()
}

// Modern — each iteration has its own variable
for _, v := range items {
    go func() { use(v) }()
}
```

### Range Over Functions / Iterators (Go 1.23+)

```go
// Define iterator
func Backward[E any](s []E) iter.Seq2[int, E] {
    return func(yield func(int, E) bool) {
        for i := len(s) - 1; i >= 0; i-- {
            if !yield(i, s[i]) { return }
        }
    }
}

// Use in for-range
for i, v := range Backward(mySlice) { ... }
```

### Standard Library Iterators (Go 1.23+)

```go
// slices
for i, v := range slices.All(s) { ... }
for i, v := range slices.Backward(s) { ... }
collected := slices.Collect(iterator)
slices.AppendSeq(s, iterator)

// maps
for k, v := range maps.All(m) { ... }
keys := slices.Collect(maps.Keys(m))
sortedKeys := slices.Sorted(maps.Keys(m))

// strings — iterator-based splitting (avoids allocation)
for line := range strings.Lines(text) { ... }
for part := range strings.SplitSeq(s, ",") { ... }
```

### Use `slices` and `maps` Over Manual Loops

```go
// Old
found := false
for _, v := range items {
    if v == target { found = true; break }
}

// Modern
found := slices.Contains(items, target)

// Old
sort.Slice(items, func(i, j int) bool { return items[i] < items[j] })

// Modern
slices.Sort(items)

// Old
dst := make(map[K]V, len(src))
for k, v := range src { dst[k] = v }

// Modern
dst := maps.Clone(src)
maps.Copy(dst, src)
```

### Use `min` / `max` Builtins (Go 1.21+)

```go
// Old
if a < b { result = a } else { result = b }

// Modern
result := min(a, b)
result := max(a, b, c)  // variadic
```

### Use `cmp.Or` for Defaults (Go 1.22+)

```go
// Old
port := cfg.Port
if port == 0 { port = 8080 }

// Modern
port := cmp.Or(cfg.Port, 8080)
name := cmp.Or(cfg.Name, env.Name, "default")
```

### Use `strings.Cut` Over Index+Slice (Go 1.18+)

```go
// Old
i := strings.Index(s, "=")
if i >= 0 { key, val = s[:i], s[i+1:] }

// Modern
key, val, ok := strings.Cut(s, "=")
```

### Enhanced HTTP Routing (Go 1.22+)

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /api/v1/items/{id}", handleGetItem)
mux.HandleFunc("POST /api/v1/items", handleCreateItem)
mux.HandleFunc("DELETE /api/v1/items/{id}", handleDeleteItem)
mux.HandleFunc("/files/{path...}", handleFiles)  // multi-segment wildcard

func handleGetItem(w http.ResponseWriter, r *http.Request) {
    id := r.PathValue("id")
    // ...
}
```

### `reflect.TypeFor[T]()` (Go 1.22+)

```go
// Old
reflect.TypeOf((*MyInterface)(nil)).Elem()

// Modern
reflect.TypeFor[MyInterface]()
```

### `new()` with Initial Value (Go 1.26+)

```go
// Old
func ptr[T any](v T) *T { return &v }
x := ptr(42)

// Modern
x := new(42)          // *int pointing to 42
s := new("hello")     // *string
```

### `errors.AsType` (Go 1.26+)

```go
// Old
var myErr *MyError
if errors.As(err, &myErr) { use(myErr) }

// Modern
if myErr, ok := errors.AsType[*MyError](err); ok { use(myErr) }
```

### `sync.WaitGroup.Go` (Go 1.25+)

```go
// Old
wg.Add(1)
go func() { defer wg.Done(); work() }()

// Modern
wg.Go(func() { work() })
```

### Testing: `b.Loop()` (Go 1.24+)

```go
// Old — setup runs N times
func BenchmarkFoo(b *testing.B) {
    for i := 0; i < b.N; i++ {
        foo()
    }
}

// Modern — setup runs once
func BenchmarkFoo(b *testing.B) {
    for b.Loop() {
        foo()
    }
}
```

### Testing: `t.Context()` (Go 1.24+)

```go
// Old
ctx, cancel := context.WithCancel(context.Background())
defer cancel()

// Modern
ctx := t.Context()  // auto-canceled when test ends
```

### Testing: `synctest` (Go 1.25+)

```go
import "testing/synctest"

func TestConcurrent(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        go func() {
            time.Sleep(time.Hour)  // instant in virtual time
        }()
        synctest.Wait()  // waits for all goroutines to block
    })
}
```

---

## 10. Testing

### Table-Driven Tests

```go
func TestBundlePolicy(t *testing.T) {
    tests := []struct {
        name     string
        input    string
        expected BundlePolicy
    }{
        {"balanced", "balanced", BundlePolicyBalanced},
        {"max-compat", "max-compat", BundlePolicyMaxCompat},
        {"unknown", "foobar", BundlePolicyUnknown},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := newBundlePolicy(tt.input)
            assert.Equal(t, tt.expected, got)
        })
    }
}
```

### Key Testing Rules

- Use `t.Run()` for subtests
- Use `t.Helper()` in test helpers
- Use `t.Fatal` only for setup failures — use `t.Error` in goroutines
- Include positive, negative, boundary, nil, zero, and max-value cases
- Run with `-race` flag always

### Assertion Style (pion uses testify)

```go
import "github.com/stretchr/testify/assert"

assert.NoError(t, err)
assert.Equal(t, expected, actual)
assert.NotNil(t, result)
assert.True(t, condition, "context: %v", detail)
```

### Error Messages

Always include: what was wrong, inputs, got, expected:

```go
t.Errorf("Lookup(%q) = %d; want %d", tt.input, got, tt.want)
```

### Test File Organization

- Tests in same package (not `_test` package)
- `filename_test.go` alongside source
- Build-tag variants: `filename_go_test.go`, `filename_js_test.go`
- Test fixtures in `testdata/` directory

### Test Helpers

```go
func newTestPair(t *testing.T) (*PeerConnection, *PeerConnection) {
    t.Helper()
    // setup...
    t.Cleanup(func() { closePair(pc1, pc2) })
    return pc1, pc2
}
```

---

## 11. Documentation & Comments

### Rules

- All exported names **must** have doc comments
- Comments are complete English sentences beginning with the declared name
- Use `//` comments, not `/* */`

### Package Comments

```go
// Package rtcerr implements the error wrappers defined throughout the
// WebRTC 1.0 specifications.
package rtcerr
```

### Type & Function Comments

```go
// DataChannel represents a WebRTC DataChannel.
// The DataChannel interface represents a network channel
// which can be used for bidirectional peer-to-peer transfers of arbitrary data.
type DataChannel struct { ... }

// Bind is called by the PeerConnection after negotiation is complete.
// This asserts that the code requested is supported by the remote peer.
func (s *TrackLocalStaticRTP) Bind(ctx TrackLocalContext) (RTPCodecParameters, error) { ... }
```

### Content Principles

- Comments explain **what** and **why**, not **how**
- If you need a long comment to explain code, rewrite the code
- Do not add comments that restate the code

### License Header (pion convention)

```go
// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT
```

---

## 12. Code Organization Within Files

Follow this ordering:

```go
// 1. License header (SPDX)
// 2. Build tags (if needed)
//go:build !js

// 3. Package declaration
package webrtc

// 4. Imports (stdlib, then external, then internal — goimports handles this)
import (
    "context"
    "fmt"
    "sync"

    "github.com/pion/logging"

    "github.com/vtpl1/vms/internal/domain/camera"
)

// 5. Constants
const (
    maxRetries    = 3
    defaultBuffer = 4096
)

// 6. Sentinel errors
var (
    ErrNotFound    = errors.New("not found")
    ErrUnavailable = errors.New("unavailable")
)

// 7. Type definitions
type Service struct { ... }

// 8. Constructor
func NewService(...) *Service { ... }

// 9. Exported methods
func (s *Service) Process(ctx context.Context) error { ... }

// 10. Unexported methods
func (s *Service) validate() error { ... }

// 11. Helper / free functions
func parseConfig(raw string) Config { ... }
```

---

## 13. Logging

### Logger Setup (pion pattern)

```go
type Service struct {
    log logging.LeveledLogger
}

func NewService(logFactory logging.LoggerFactory) *Service {
    return &Service{
        log: logFactory.NewLogger("service-name"),
    }
}
```

### Usage

```go
s.log.Infof("Processing inspection %s", id)
s.log.Warnf("Retry %d/%d for %s", attempt, maxRetries, op)
s.log.Errorf("Failed to register codecs: %v", err)
```

### Structured Logging with slog (Go 1.21+)

For new services, prefer `log/slog`:

```go
slog.Info("processing inspection",
    "id", id,
    "status", status,
)

// Fan-out to multiple handlers (Go 1.26+)
handler := slog.NewMultiHandler(jsonHandler, consoleHandler)
```

---

## 14. Build Tags & Platform Support

### Format (Go 1.17+ syntax)

```go
//go:build !js
//go:build js && wasm
//go:build linux && amd64
```

### File Naming Convention

```
datachannel.go           -- shared code
datachannel_js.go        -- JavaScript/WASM only
datachannel_linux.go     -- Linux only
datachannel_test.go      -- shared tests
datachannel_go_test.go   -- native Go tests
datachannel_js_test.go   -- JS tests
```

---

## 15. Linting

### Recommended golangci-lint Configuration

Key linters to enable:

| Linter | Purpose |
|--------|---------|
| `errcheck` | Ensure errors are checked |
| `errname` | Error variable naming (`Err` prefix) |
| `errorlint` | Correct error wrapping/comparison |
| `exhaustive` | Enum switch completeness |
| `forbidigo` | Ban `fmt.Print`, `log.Fatal`, `panic` |
| `gocognit` | Cognitive complexity |
| `govet` | Suspicious constructs |
| `revive` | Extensible linting (prefer `any` over `interface{}`) |
| `staticcheck` | Advanced static analysis |
| `unparam` | Unused function parameters |
| `misspell` | Spelling errors in comments |

### Run Modernizers (Go 1.26+)

```bash
go fix ./...  # applies ~26 modernizer analyzers automatically
```

Key modernizers: `rangeint`, `forvar`, `minmax`, `slicescontains`, `slicessort`, `stringscut`, `waitgroup`, `bloop`, `testingcontext`, `errorsastype`, `newexpr`, `omitzero`, `atomic`.

---

## 16. Anti-Patterns

| Anti-Pattern | Problem | Fix |
|---|---|---|
| `panic` for error handling | Crashes program | Return errors as values |
| `result, _ := f()` | Hides failures | Check and handle every error |
| `SCREAMING_SNAKE_CASE` | Not idiomatic Go | Use `MixedCaps` |
| `Get` prefix on getters | Redundant | Just `Name()` not `GetName()` |
| `this`/`self` receiver | Not idiomatic | Use 1–2 letter abbreviation |
| `interface{}` | Outdated | Use `any` |
| `for i := 0; i < n; i++` | Outdated | Use `for i := range n` |
| `v := v` in loops | Unnecessary since Go 1.22 | Remove it |
| `sort.Slice(s, less)` | Outdated | Use `slices.Sort(s)` |
| Manual contains loop | Verbose | Use `slices.Contains` |
| `if a < b { x = a }` | Verbose | Use `min(a, b)` |
| Store `context.Context` in struct | Wrong lifecycle | Pass as first parameter |
| Generic packages (`util`) | Dumping ground | Name by purpose |
| Log AND return same error | Duplicated reporting | Handle at one level only |
| Deep package nesting | Cognitive load | Flat hierarchies, 1–2 levels |
| Mixed pointer/value receivers | Confusing API | Pick one per type |
| `import .` in production | Obscures origin | Use explicit qualification |
| `else` after error return | Unnecessary nesting | Return early |
| `interface{}` in new code | Outdated syntax | Use `any` (Go 1.18+) |
| `wg.Add(1); go func(){ defer wg.Done() }` | Verbose, error-prone | Use `wg.Go(f)` (Go 1.25+) |
| `for i := 0; i < b.N; i++` in benchmarks | Setup re-runs | Use `for b.Loop()` (Go 1.24+) |
| `strings.Split` in range | Allocates slice | Use `strings.SplitSeq` (Go 1.24+) |
| `omitempty` on struct fields | Doesn't work correctly | Use `omitzero` (Go 1.24+) |
| `reflect.TypeOf((*T)(nil)).Elem()` | Verbose | Use `reflect.TypeFor[T]()` (Go 1.22+) |

---

## Quick Reference: Modern Go Replacements

| Old Pattern | Modern Replacement | Since |
|---|---|---|
| `interface{}` | `any` | 1.18 |
| `strings.Index` + slice | `strings.Cut` | 1.18 |
| `HasPrefix` + `TrimPrefix` | `strings.CutPrefix` | 1.20 |
| `if a < b` conditional assign | `min()` / `max()` | 1.21 |
| `sort.Slice` | `slices.Sort` / `slices.SortFunc` | 1.21 |
| Manual loop search | `slices.Contains` | 1.21 |
| Map copy loop | `maps.Clone` / `maps.Copy` | 1.21 |
| `for i := 0; i < n; i++` | `for i := range n` | 1.22 |
| `v := v` in loop body | Remove it | 1.22 |
| `reflect.TypeOf((*T)(nil)).Elem()` | `reflect.TypeFor[T]()` | 1.22 |
| 3rd-party HTTP router (basic) | `http.HandleFunc("GET /path/{id}", h)` | 1.22 |
| `tools.go` blank imports | `tool` directive in `go.mod` | 1.24 |
| `omitempty` on structs | `omitzero` | 1.24 |
| `for i := 0; i < b.N; i++` | `for b.Loop()` | 1.24 |
| `context.WithCancel` in tests | `t.Context()` | 1.24 |
| `runtime.SetFinalizer` | `runtime.AddCleanup` | 1.24 |
| `for range strings.Split(s, d)` | `for range strings.SplitSeq(s, d)` | 1.24 |
| `wg.Add; go func; defer Done` | `wg.Go(f)` | 1.25 |
| `var e *T; errors.As(err, &e)` | `errors.AsType[*T](err)` | 1.26 |
| Pointer helper `ptr(v)` | `new(expr)` | 1.26 |
| `atomic.AddInt32(&x, 1)` | `x.Add(1)` (typed atomics) | 1.19 |
| `[]byte(fmt.Sprintf(...))` | `fmt.Appendf(nil, ...)` | 1.19 |

---

## Sources

- [pion/webrtc](https://github.com/pion/webrtc) — reference implementation analyzed
- [Google Go Style Guide](https://google.github.io/styleguide/go/)
- [Effective Go](https://go.dev/doc/effective_go)
- [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments)
- [Go 1.22–1.26 Release Notes](https://go.dev/doc/)
- [Go `fix` Modernizers](https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/modernize)
- [Dave Cheney — Practical Go](https://dave.cheney.net/practical-go)
