# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-08-16

### Security

- Mandatory Bearer token authentication for both the proxy and the dashboard.
- If `--auth-token` is not provided, a cryptographically random 256-bit token is generated on startup.
- Dashboard binds to `127.0.0.1:9091` by default instead of `:9091`.
- Proxy binds to `127.0.0.1:9090` by default instead of `:9090`.
- Strict CORS policy allowing only local origins (`localhost:9091`, `127.0.0.1:9091`).
- Constant-time token comparison using `crypto/subtle` to prevent timing attacks.
- Maximum of 100 concurrent WebSocket clients.
- Read timeout on WebSocket connections.
- Model name validation to prevent injection.
- HTTP clients configured with timeouts.
- Optional `--skip-localhost-auth` flag to allow local clients (e.g. `ollama run`) to bypass authentication.

### Added

- New `internal/auth` package for unified authentication handling.
- New `internal/config` package for centralized configuration, flags, and environment variables.
- Structured logging with `log/slog`.
- Graceful shutdown of the dashboard and WebSocket connections.
- Descriptive constants for limits and default values.
- Optional `--skip-localhost-auth` flag and `OLLAMA_MONITOR_SKIP_LOCALHOST_AUTH` environment variable.

### Tests

- Authentication tests (`internal/auth`).
- Configuration tests (`internal/config`).
- Proxy security tests.
- Dashboard tests for authentication, WebSocket, and CORS.

### CI/CD

- New `ci.yml` workflow with `go mod tidy`, `gofmt`, `go vet`, `go test -race`, and build checks.
- Dependabot configuration for weekly dependency updates.
- Enhanced GoReleaser configuration with source archives, checksums, universal macOS binaries, and grouped release notes.

### Changed

- Migrated WebSocket library from `gorilla/websocket` to `coder/websocket`.
- Updated project documentation to English.
