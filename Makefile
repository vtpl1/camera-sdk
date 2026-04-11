.PHONY: build lint test test-cover fmt vet vuln check clean discover

# Build all packages and the CLI binary.
build:
	go build ./...
	go build -o bin/discover ./cmd/discover

# Run golangci-lint (installed as go tool).
lint:
	go tool golangci-lint run ./...

# Run tests with race detector.
test:
	go test -race -count=1 ./...

# Run tests with coverage report.
test-cover:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# Format code with gofumpt and goimports.
fmt:
	go tool golangci-lint run --fix ./...

# Run go vet.
vet:
	go vet ./...

# Scan dependencies and stdlib for known vulnerabilities.
# Required by GO_CODING_STYLE_GUIDE.md §2 non-negotiable #11.
vuln:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# Aggregate check target for CI: build, vet, lint, test, vuln scan.
check: build vet lint test vuln

# Remove build artifacts.
clean:
	rm -rf bin/ coverage.out coverage.html

# Run the discovery CLI (pass ARGS="..." for flags).
discover:
	go run ./cmd/discover $(ARGS)
