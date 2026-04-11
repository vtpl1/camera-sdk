# Go Coding Style Guide

Based on: Go Code Review Comments, Effective Go, the Google Go Style Guide, current Go 1.24-1.26 features, and production concerns around security, concurrency, and operability.

Go version target: 1.26+

---

## 1. Scope

This document is normative for new Go code in this repository.

Use it as the default unless:

- an existing package already follows a different local convention that should not be churned
- a platform, protocol, or dependency requires a different pattern
- a reviewer explicitly approves an exception

When you break a rule on purpose, leave a short comment or note in review explaining why.

---

## 2. Non-Negotiables

Every new package, service, or meaningful refactor must follow these rules:

1. Run `gofmt` and `goimports`.
2. Check every error or return it.
3. Pass `context.Context` as the first parameter for request-scoped or cancelable work.
4. Do not store `context.Context` in a struct.
5. Do not use `panic` for normal error handling.
6. Do not use `log.Fatal` outside `main()`, and do not use it in background goroutines.
7. Do not start a goroutine unless you can explain how it terminates.
8. Do not read unbounded network or request bodies.
9. Do not log secrets, tokens, passwords, session cookies, or full raw PII payloads.
10. Use parameterized SQL. Never build SQL by concatenating untrusted input.
11. Run `go test`, `go vet`, and `govulncheck` in CI on every PR. Run `go test -race` where the target platform and toolchain support it.

---

## 3. Project Structure

Prefer a package layout that reflects domain boundaries and runtime boundaries:

```text
cmd/<service>/main.go
internal/domain/<domain>/
internal/service/<domain>/
internal/adapter/<system>/
internal/transport/http/
internal/transport/grpc/
internal/transport/ws/
pkg/
api/proto/<domain>/v1/
migrations/
deploy/
```

Rules:

- Keep `main` thin. Move real logic into importable packages.
- Use `internal/` for implementation details that should not be imported externally.
- Create a package only when it provides one coherent responsibility.
- Avoid dumping-ground package names such as `util`, `helper`, `common`, `base`, and `misc`.
- Prefer shallow package paths over deep nesting.

Tooling dependencies belong in `go.mod` using the `tool` directive:

```go
tool (
    golang.org/x/tools/cmd/stringer
    golang.org/x/vuln/cmd/govulncheck
    honnef.co/go/tools/cmd/staticcheck
)
```

---

## 4. Naming

### Packages

- Use lowercase package names.
- Prefer short, specific names: `alarm`, `camera`, `http`, `rtcerr`.
- Do not use underscores or mixed caps.
- Do not repeat the package name in exported identifiers.

```go
// Good
alarm.New()
camera.Config{}

// Bad
alarm.NewAlarm()
camera.CameraConfig{}
```

### Types

- Exported types: `PeerConnection`, `InspectionService`, `ICETransport`
- Unexported types: `trackBinding`, `packetBuffer`, `peerState`

### Interfaces

- Define interfaces where they are consumed, not where they are implemented.
- Keep interfaces small.
- Do not create interfaces before there is an actual call site that needs one. A test that wants to mock the type is not, on its own, a call site.
- Use `-er` names only when the interface really models one method.

### Methods and Functions

- Constructors: `New()` or `NewXxx()`
- Getters: no `Get` prefix
- Use verbs for expensive or side-effecting operations: `Fetch`, `Compute`, `Parse`, `Start`

### Receivers and Variables

- Use short, stable receiver names: `s`, `r`, `pc`, `db`
- Never use `this`, `self`, or `me`
- Variable names should match scope size

### Pointer vs Value Receivers

Pick one receiver style per type and stay consistent. Mixing pointer and value receivers on the same type is confusing and interacts badly with interface satisfaction.

Use **pointer receivers** when:

- The method mutates the receiver.
- The struct is large enough that copying it is wasteful.
- The type contains a `sync.Mutex`, `sync.WaitGroup`, or any other value that must not be copied.
- You expect most other methods on the type to be pointer receivers (consistency wins).

Use **value receivers** for small, immutable, value-semantics types such as `time.Time`, small IDs, or simple wrappers.

When in doubt, use a pointer receiver.

### Constants and Initialisms

- Use `MixedCaps`, not `SCREAMING_SNAKE_CASE`
- Keep initialisms consistently cased: `URL`, `HTTP`, `ID`, `JSON`, `ICE`

### Errors

- Sentinel errors: `ErrNotFound`, `ErrTimeout`
- Private sentinel errors: `errClosed`, `errShortWrite`
- Error types: `ValidationError`, `PathError`
- Error strings: lowercase, no trailing punctuation

---

## 5. Error Handling

### Required Rules

1. Never ignore an error unless there is a documented reason.
2. Either handle an error or return it. Do not log it and return it from the same layer.
3. Wrap errors with context using `%w`.
4. Prefer early returns; keep the happy path unindented.

```go
cfg, err := loadConfig(path)
if err != nil {
    return fmt.Errorf("load config %q: %w", path, err)
}
```

### Sentinels vs Typed Errors

Use sentinel errors when callers only need to match a condition:

```go
var ErrNotFound = errors.New("not found")
```

Use typed errors when callers need structured information:

```go
type ValidationError struct {
    Field   string
    Message string
    Err     error
}

func (e *ValidationError) Error() string {
    if e.Err == nil {
        return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Message)
    }
    return fmt.Sprintf("validation failed on %s: %s: %v", e.Field, e.Message, e.Err)
}

func (e *ValidationError) Unwrap() error { return e.Err }
```

### Matching

```go
if errors.Is(err, ErrNotFound) {
    // ...
}

var valErr *ValidationError
if errors.As(err, &valErr) {
    // ...
}
```

### Panic Policy

- Do not `panic` for normal control flow.
- Library code must not call `log.Fatal`.
- Panics are acceptable only for true programmer errors or impossible initialization states.

### Common Mistakes

**Ignoring an error:**

```go
// Bad — silent failure
result, _ := loadConfig(path)

// Good
result, err := loadConfig(path)
if err != nil {
    return fmt.Errorf("load config %q: %w", path, err)
}
```

**Logging and returning the same error:**

```go
// Bad — caller will log it again at the next layer
if err != nil {
    logger.Error("load config", "err", err)
    return err
}

// Good — wrap with context, log once near the top of the call stack
if err != nil {
    return fmt.Errorf("load config: %w", err)
}
```

**Wrapping with `%v` instead of `%w`:**

```go
// Bad — errors.Is / errors.As cannot see through %v
return fmt.Errorf("load config: %v", err)

// Good — preserves the chain
return fmt.Errorf("load config: %w", err)
```

**Comparing wrapped errors with `==`:**

```go
// Bad — fails the moment anyone wraps the error
if err == sql.ErrNoRows {
    // ...
}

// Good — walks the wrap chain
if errors.Is(err, sql.ErrNoRows) {
    // ...
}
```

---

## 6. Constructors and Configuration

Prefer explicit constructors with validation:

```go
func NewCertificate(key crypto.PrivateKey, tpl x509.Certificate) (*Certificate, error) {
    if len(tpl.Subject.CommonName) > 65535 {
        return nil, fmt.Errorf("common name too long: %w", ErrStringSizeLimit)
    }

    return &Certificate{
        privateKey: key,
        x509Cert:   tpl,
    }, nil
}
```

Use struct config when the object has stable, named inputs:

```go
type Config struct {
    Addr        string
    ReadTimeout time.Duration
    TLS         *tls.Config
}
```

Use functional options when:

- there are many optional fields
- defaults matter
- you want call sites to be readable without zero-value ambiguity

Use pointers in config structs only when you must distinguish "unset" from "set to zero".

```go
type DataChannelInit struct {
    Ordered        *bool   `json:"ordered,omitempty"`
    Protocol       *string `json:"protocol,omitempty"`
    Negotiated     *bool   `json:"negotiated,omitempty"`
    MaxRetransmits *uint16 `json:"maxRetransmits,omitempty"`
}
```

For `encoding/json` v1, use `omitzero` for struct-typed fields when zero-value omission is intended:

```go
type Event struct {
    ID        string    `json:"id"`
    CreatedAt time.Time `json:"createdAt,omitzero"`
    Metadata  Metadata  `json:"metadata,omitzero"`
}
```

JSON guidance:

- Use `encoding/json` v1 by default when stability matters.
- Be explicit about validation because v1 is permissive around some inputs.
- `encoding/json/v2` is available in Go 1.26 behind the `GOEXPERIMENT=jsonv2` flag. Evaluate it only when you intentionally want its stricter semantics and accept its experimental status.

---

## 7. Interfaces and Dependency Boundaries

Rules:

1. Accept interfaces, return concrete types, unless there is a strong reason not to.
2. Define repository or adapter contracts near the domain or service that consumes them.
3. Do not return interfaces just to hide an implementation type.

```go
type Repository interface {
    Get(ctx context.Context, id uuid.UUID) (*Camera, error)
    List(ctx context.Context, filter Filter) ([]*Camera, error)
    Create(ctx context.Context, cam *Camera) error
    Update(ctx context.Context, cam *Camera) error
    Delete(ctx context.Context, id uuid.UUID) error
}
```

Prefer concrete dependency injection at the service edge:

```go
type InspectionService struct {
    repo   inspection.Repository
    logger *slog.Logger
}

func NewInspectionService(repo inspection.Repository, logger *slog.Logger) *InspectionService {
    return &InspectionService{repo: repo, logger: logger}
}
```

---

## 8. Concurrency

### General Rules

1. Prefer synchronous functions. Let callers add concurrency.
2. Every goroutine must have a termination path.
3. Protect shared mutable state with a mutex, channel ownership, or typed atomics.
4. Do not mix atomics and mutexes for the same field unless the synchronization design is explicit and documented.
5. Do not capture mutable loop state accidentally, even though Go 1.22 fixed the most common range-variable bug. Be deliberate.

### Mutexes and Atomics

```go
type PeerConnection struct {
    mu     sync.RWMutex
    closed atomic.Bool
}

func (pc *PeerConnection) IsClosed() bool {
    return pc.closed.Load()
}

func (pc *PeerConnection) ConnectionState() PeerConnectionState {
    pc.mu.RLock()
    defer pc.mu.RUnlock()
    return pc.connectionState
}
```

Prefer typed atomics over the old untyped `sync/atomic` helpers.

### WaitGroups

Prefer `WaitGroup.Go` in Go 1.25+:

```go
var wg sync.WaitGroup
wg.Go(func() { work() })
wg.Wait()
```

Do not let functions passed to `wg.Go` panic.

### `errgroup`

Prefer `errgroup.WithContext` when sibling tasks should fail together.

```go
g, ctx := errgroup.WithContext(ctx)
g.SetLimit(8)

for _, item := range items {
    g.Go(func() error {
        return process(ctx, item)
    })
}

if err := g.Wait(); err != nil {
    return err
}
```

Use `SetLimit` when fan-out comes from external input or unbounded collections.

### Context

Rules:

- `context.Context` is the first parameter.
- Do not store context in structs.
- Use `context.Background()` only at process roots or tests.
- Use cancellation and deadlines for I/O and long-running work.
- Use `context.WithCancelCause` when downstream code benefits from knowing why cancellation happened.

### Common Mistakes

**Goroutine with no termination path:**

```go
// Bad — leaks for the life of the process, ignores shutdown
go func() {
    for {
        tick()
        time.Sleep(time.Second)
    }
}()

// Good — honors context cancellation
go func() {
    t := time.NewTicker(time.Second)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-t.C:
            tick()
        }
    }
}()
```

**Unbounded fan-out over external input:**

```go
// Bad — one request can spawn N goroutines for any N the client sends
for _, item := range items {
    go process(item)
}

// Good — bounded concurrency, shared cancellation, error propagation
g, ctx := errgroup.WithContext(ctx)
g.SetLimit(32)
for _, item := range items {
    g.Go(func() error { return process(ctx, item) })
}
if err := g.Wait(); err != nil {
    return err
}
```

**Storing context in a struct:**

```go
// Bad — couples the struct to one request's lifetime
type Service struct {
    ctx context.Context
    db  *sql.DB
}

// Good — context is a per-call parameter
type Service struct {
    db *sql.DB
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Thing, error) {
    // ...
}
```

**Discarding the cancel function from `WithCancel` / `WithTimeout`:**

```go
// Bad — leaks the context's resources until the parent is cancelled
ctx, _ := context.WithTimeout(parent, 5*time.Second)

// Good — always call cancel
ctx, cancel := context.WithTimeout(parent, 5*time.Second)
defer cancel()
```

---

## 9. Service Lifecycle and Graceful Shutdown

Every `cmd/<service>/main.go` must support clean shutdown on `SIGINT` and `SIGTERM`.

### Required Pattern

```go
func main() {
    logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()

    db, err := sql.Open("postgres", dsn)
    if err != nil {
        logger.Error("open db", "err", err)
        os.Exit(1)
    }
    defer db.Close()

    mux := http.NewServeMux()
    mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "text/plain; charset=utf-8")
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte("ok"))
    })

    cop := http.NewCrossOriginProtection()
    if err := cop.AddTrustedOrigin("https://console.example.com"); err != nil {
        logger.Error("configure trusted origin", "err", err)
        os.Exit(1)
    }

    srv := &http.Server{
        Addr:              ":8080",
        Handler:           cop.Handler(mux),
        ReadHeaderTimeout: 5 * time.Second,
        WriteTimeout:      30 * time.Second,
        IdleTimeout:       60 * time.Second,
        MaxHeaderBytes:    1 << 20,
    }

    serverErr := make(chan error, 1)
    go func() {
        if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
            serverErr <- err
        }
        close(serverErr)
    }()

    select {
    case <-ctx.Done():
    case err := <-serverErr:
        if err != nil {
            logger.Error("server failed", "err", err)
        }
    }

    shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()

    if err := srv.Shutdown(shutdownCtx); err != nil {
        logger.Error("http shutdown failed", "err", err)
    }
}
```

### Required Rules

1. Prefer `signal.NotifyContext` over manual signal channels.
2. Never use bare `http.ListenAndServe` when the service must shut down cleanly.
3. Set `ReadHeaderTimeout`, `WriteTimeout`, `IdleTimeout`, and `MaxHeaderBytes` on internet-facing HTTP servers.
4. Limit request bodies with `http.MaxBytesReader` before reading or decoding.
5. Use `http.NewCrossOriginProtection()` for browser-facing state-changing endpoints unless equivalent CSRF protection already exists.
6. Return background server errors to `main()` and shut down explicitly.
7. Close every opened resource. Pair acquisition with `defer Close()` on the very next line — `defer` is cheap since Go 1.14, and colocating acquisition with cleanup is the most reliable way to keep the pair in sync as code evolves.
8. Set a bounded shutdown timeout.
9. Call `grpcSrv.GracefulStop()` for gRPC before process exit.

### Anti-Patterns

```go
// Bad: no shutdown path
go http.ListenAndServe(":9100", mux)

// Bad: background goroutine exits the process immediately
go func() {
    log.Fatal(http.ListenAndServe(":8080", mux))
}()

// Bad: shutdown context created but never used
shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
_ = shutdownCtx

// Bad: internet-facing server with no limits
srv := &http.Server{Addr: ":8080", Handler: mux}

// Bad: unbounded body read
body, err := io.ReadAll(r.Body)
_ = body
_ = err
```

---

## 10. Security Defaults

Security rules are style rules in production systems.

### Randomness and Secrets

- Never use `math/rand` for tokens, passwords, session IDs, CSRF secrets, or API keys.
- Use `crypto/rand`.
- For text secrets, `rand.Text()` is acceptable in Go 1.24+.

### HTTP and Input Handling

- Use `html/template` for HTML output, not `text/template`.
- Bound request size before decode.
- Validate path, query, header, and body inputs explicitly.
- Reject or ignore unknown fields only intentionally.
- Avoid decoding arbitrary JSON directly into broad `map[string]any` structures unless there is a strong reason.

### Database Access

- Use `QueryContext`, `ExecContext`, and `PrepareContext`.
- Always parameterize SQL.
- Close `Rows` and check `rows.Err()`.
- Use transactions for multi-step state changes.

### Process and OS Interaction

- Prefer library APIs over shelling out.
- If you must call external commands, use `exec.CommandContext`.
- Never interpolate untrusted input into shell commands.

### Dependency and Vulnerability Management

- Keep Go and dependencies current.
- Run `govulncheck ./...` in CI and before releases.
- Review dependency upgrades, do not blindly auto-upgrade.

### Common Mistakes

**Insecure randomness for tokens or IDs:**

```go
// Bad — math/rand is predictable
token := strconv.Itoa(rand.Int())

// Good — crypto/rand, Go 1.24+
token := rand.Text()
```

**Unbounded request body:**

```go
// Bad — the client controls your memory
body, err := io.ReadAll(r.Body)

// Good — cap before reading
r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MiB
body, err := io.ReadAll(r.Body)
```

**String-concatenated SQL:**

```go
// Bad — SQL injection
q := "SELECT * FROM users WHERE email = '" + email + "'"
rows, err := db.QueryContext(ctx, q)

// Good — parameterized
rows, err := db.QueryContext(ctx,
    "SELECT id, name FROM users WHERE email = ?", email)
```

**`text/template` for HTML output:**

```go
// Bad — no HTML escaping, XSS-prone
import "text/template"

// Good — context-aware escaping
import "html/template"
```

**Forgetting to check `rows.Err()`:**

```go
// Bad — iteration errors are silently swallowed
for rows.Next() {
    // ...
}
rows.Close()

// Good
defer rows.Close()
for rows.Next() {
    // ...
}
if err := rows.Err(); err != nil {
    return fmt.Errorf("scan users: %w", err)
}
```

---

## 11. Testing

### Required Rules

1. Prefer table-driven tests.
2. Use `t.Run()` for subtests when cases are logically distinct.
3. Use `t.Helper()` in helpers.
4. Call `t.Fatal` and `t.FailNow` only from the test goroutine.
5. Cover positive, negative, boundary, zero-value, nil, and malformed-input cases.
6. Add fuzz tests for parsers, protocol handlers, decoders, and boundary-heavy code.
7. Run `-race` in CI on supported platforms.

### Example

```go
func TestBundlePolicy(t *testing.T) {
    tests := []struct {
        name string
        in   string
        want BundlePolicy
    }{
        {name: "balanced", in: "balanced", want: BundlePolicyBalanced},
        {name: "unknown", in: "foobar", want: BundlePolicyUnknown},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := newBundlePolicy(tt.in)
            assert.Equal(t, tt.want, got)
        })
    }
}
```

### Fuzzing

```go
func FuzzParsePacket(f *testing.F) {
    f.Add([]byte{0x01, 0x02})

    f.Fuzz(func(t *testing.T, data []byte) {
        _, _ = ParsePacket(data)
    })
}
```

Rules:

- Store seed corpora in `testdata/fuzz/<Name>/`
- Prefer invariants, round-trips, and crash-freedom checks
- Use `t.Context()` in tests when cancellation should follow test lifetime
- Use `testing/synctest` for concurrency-heavy code when virtual time helps

---

## 12. Logging and Observability

Prefer structured logging for new code.

### Rules

1. Use `log/slog` for new services unless the package already uses a different logger consistently.
2. Log enough context to debug the failure once.
3. Do not log the same error repeatedly at multiple layers.
4. Never log secrets or raw sensitive payloads.
5. Prefer fields over formatted blobs.

### Example

```go
logger.Info("processing inspection",
    "inspection_id", id,
    "status", status,
)
```

### Redaction

```go
type Secret string

func (Secret) LogValue() slog.Value {
    return slog.StringValue("[redacted]")
}
```

Use `LogValuer` or `HandlerOptions.ReplaceAttr` for central redaction.

---

## 13. Comments and Documentation

Rules:

- All exported identifiers must have doc comments.
- Comments should explain what or why, not restate how.
- Use complete English sentences.
- Prefer `//` comments.
- Rewrite unclear code instead of explaining it with a long comment block.

Package comment example:

```go
// Package rtcerr defines error wrappers used by the RTC stack.
package rtcerr
```

---

## 14. File Organization

Default order within a file:

1. License header
2. Build tags
3. Package declaration
4. Imports
5. Constants
6. Variables and sentinels
7. `init()` (only when unavoidable)
8. Types
9. Constructors
10. Exported methods
11. Unexported methods
12. Helpers

Let `goimports` manage import grouping.

---

## 15. Build Tags and Platform Files

Use exactly one `//go:build` line per file.

```go
//go:build linux && amd64

package foo
```

Rules:

- Follow the build tag with a blank line.
- Keep platform-specific behavior in platform-specific files.
- Prefer filename constraints such as `_linux.go`, `_windows.go`, `_js.go`.

---

## 16. Modern Go Guidance

Adopt newer standard library and language features when they improve clarity.

Prefer:

- `for i := range n` over `for i := 0; i < n; i++` when it is clearer
- `strings.Cut` over `Index` plus slicing
- `slices.Contains`, `slices.Sort`, `maps.Clone`, `maps.Copy`
- `min` and `max`
- `reflect.TypeFor[T]()`
- `sync.WaitGroup.Go`
- `testing.B.Loop()`
- `testing.T.Context()`

Do not force a modern replacement when it makes code less readable.

---

## 17. Linting and Merge Gates

### Minimum CI Commands

Run `-race` where the target platform and toolchain support it:

```bash
go test ./...
go test -race ./...
go vet ./...
govulncheck ./...
```

### Recommended `golangci-lint` Checks

- `errcheck`
- `errname`
- `errorlint`
- `exhaustive`
- `forbidigo`
- `gosec`
- `govet`
- `bodyclose`
- `rowserrcheck`
- `sqlclosecheck`
- `staticcheck`
- `revive`
- `misspell`

Pay attention in particular to these `govet` analyzers:

- `lostcancel`
- `testinggoroutine`
- `waitgroup`
- `slog`
- `stdversion`

Run the `modernize` analyzer periodically (via `gopls` code actions or `golang.org/x/tools/gopls/internal/analysis/modernize`) to pick up safe rewrites for newer standard-library idioms. The legacy `go fix` tool is unrelated and only handles a small set of historical rewrites.

---

## 18. Anti-Patterns

Avoid these unless there is a documented exception. The "Caught by" column lists what will flag it automatically — rows marked *manual review* need a reviewer's eyes because no linter reliably catches them.

| Anti-pattern | Why it is bad | Preferred fix | Caught by |
|---|---|---|---|
| `result, _ := f()` | hides failure | check or return the error | `errcheck` |
| unchecked error from `defer Close()` | swallows write/flush errors | capture in a named return | `errcheck` |
| wrapping with `%v` instead of `%w` | breaks `errors.Is` / `errors.As` | use `%w` | `errorlint` |
| comparing errors with `==` | fails on wrapped errors | `errors.Is` / `errors.As` | `errorlint` |
| `panic` for normal errors | crashes process | return an error | manual review |
| `log.Fatal` in library code | exits process from the wrong layer | return an error | `revive` (deep-exit) |
| `log.Fatal` in a goroutine | skips deferred cleanup | return error to `main()` | `revive` (deep-exit) + manual |
| storing `context.Context` in a struct | wrong lifetime | pass it as first parameter | `containedctx` |
| discarding the `cancel` from `context.WithCancel` | leaks context resources | always `defer cancel()` | `govet` (lostcancel) |
| `interface{}` in new code | non-idiomatic since Go 1.18 | use `any` | `revive` (use-any) |
| `SCREAMING_SNAKE_CASE` | not idiomatic Go | use `MixedCaps` | `revive` (var-naming) |
| `GetName()` getter style | redundant | use `Name()` | manual review |
| mixed pointer and value receivers | confusing API | pick one receiver style per type | `revive` (receiver-naming) — partial; manual |
| `import .` | obscures origin | use explicit imports | `revive` (dot-imports) |
| building SQL with string concatenation | injection risk | use parameters | `gosec` (G201/G202) |
| `math/rand` for secrets | predictable output | use `crypto/rand` | `gosec` (G404) |
| `text/template` for HTML | injection risk | use `html/template` | manual review |
| unbounded `io.ReadAll` on request bodies | DoS and memory risk | use `http.MaxBytesReader` | manual review |
| unbounded goroutine fan-out | resource exhaustion | use `errgroup.SetLimit` or a worker pool | manual review |
| bare `http.ListenAndServe` in services | no graceful shutdown path | use `http.Server` plus `Shutdown` | `gosec` (G114) — partial; manual |
| unclosed HTTP response body | goroutine and fd leak | `defer resp.Body.Close()` | `bodyclose` |
| unchecked `rows.Err()` after iteration | silent query errors | check `rows.Err()` | `rowserrcheck` |
| unclosed `sql.Rows` / `sql.Stmt` | connection leak | `defer rows.Close()` | `sqlclosecheck` |
| starting a goroutine from `TestXxx` that calls `t.Fatal` | test reports wrong pass/fail | signal the main goroutine | `govet` (testinggoroutine) |

---

## 19. Before You Merge

A scannable checklist for authors and reviewers. This restates and extends §2 — §2 is the minimum bar, this is the full sweep for any non-trivial change. Tick through it on the PR.

**Formatting and hygiene**

- [ ] `gofmt` / `goimports` clean (or `gofumpt` if the module uses it)
- [ ] `golangci-lint run` clean, or each suppression has an inline comment explaining why
- [ ] No new `TODO` / `FIXME` without an owner or ticket reference

**Correctness**

- [ ] Every error is checked or returned
- [ ] Errors are wrapped with `%w` when adding context; `%v` is only used for pure formatting
- [ ] `errors.Is` / `errors.As` used for error matching — no `==` against wrapped sentinels
- [ ] No `panic` or `log.Fatal` outside `main()`
- [ ] `context.Context` is the first parameter on any request-scoped or cancelable function
- [ ] No `context.Context` stored in a struct
- [ ] Every `context.WithCancel` / `WithTimeout` / `WithDeadline` has a matching `cancel()`

**Concurrency**

- [ ] Every new goroutine has a documented termination path
- [ ] Fan-out driven by external input uses `errgroup.SetLimit` or a worker pool
- [ ] Shared mutable state is protected by mutex, channel ownership, *or* a typed atomic — not more than one, unless the design is documented
- [ ] `go test -race` passes on supported platforms

**HTTP, I/O, and database**

- [ ] Any internet-facing `http.Server` sets `ReadHeaderTimeout`, `WriteTimeout`, `IdleTimeout`, and `MaxHeaderBytes`
- [ ] Request bodies are bounded with `http.MaxBytesReader` before decoding
- [ ] HTTP response bodies are `Close`d via `defer` on the line after acquisition
- [ ] `sql.Rows` closed, and `rows.Err()` checked
- [ ] All SQL is parameterized — no string concatenation of untrusted input
- [ ] `QueryContext` / `ExecContext` used, not their non-context variants

**Security**

- [ ] No secrets, tokens, session IDs, or raw PII in logs or error messages
- [ ] `crypto/rand` (not `math/rand`) for any security-sensitive randomness
- [ ] `html/template` — not `text/template` — for HTML output
- [ ] `govulncheck ./...` clean

**Tests and docs**

- [ ] New code has tests covering positive, negative, zero-value, nil, and boundary cases
- [ ] Parsers, decoders, and protocol handlers have at least one fuzz target
- [ ] All new exported identifiers have doc comments
- [ ] CHANGELOG / release notes updated if the change is user-visible

---

## 20. Sources

- [pion/webrtc](https://github.com/pion/webrtc)
- [Google Go Style Guide](https://google.github.io/styleguide/go/)
- [Effective Go](https://go.dev/doc/effective_go)
- [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments)
- [Go release notes](https://go.dev/doc/)
- [Go Security Best Practices](https://go.dev/doc/security/best-practices)
- [Go Vulnerability Management / govulncheck](https://go.dev/doc/security/vuln/)
- [Go Race Detector](https://go.dev/doc/articles/race_detector.html)
- [`os/signal`](https://pkg.go.dev/os/signal)
- [`net/http`](https://pkg.go.dev/net/http)
- [`encoding/json`](https://pkg.go.dev/encoding/json)
- [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2)
- [Go `fix` modernizers](https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/modernize)
