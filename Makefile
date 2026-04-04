.PHONY: build lint test test-cover fmt vet clean discover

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

# Remove build artifacts.
clean:
	rm -rf bin/ coverage.out coverage.html

# Run the discovery CLI (pass ARGS="..." for flags).
discover:
	go run ./cmd/discover $(ARGS)
