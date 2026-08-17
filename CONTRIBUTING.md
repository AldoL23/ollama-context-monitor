# Contributing to Ollama Context Monitor

Thank you for your interest in contributing! This document describes the basic guidelines.

## Reporting issues

1. Search existing issues to avoid duplicates.
2. If you find a security issue, please do not open a public issue. Contact the maintainer privately.
3. Include your Go version, operating system, and steps to reproduce the problem.

## Proposing changes

1. Fork the repository.
2. Create a descriptive branch: `feature/new-feature` or `fix/specific-bug`.
3. Make sure the code passes all checks:
   ```bash
   go mod tidy
   gofmt -w .
   go vet ./...
   go test -race ./...
   ```
4. Open a Pull Request with a clear description of the changes and the reason for them.

## Code style

- Standard Go formatting (`gofmt`).
- Structured logging with `log/slog`.
- Descriptive names for constants and variables.
- Tests for new behavior, especially if it affects security.

## Areas requiring special attention

Since this project acts as a proxy between clients and Ollama, any change affecting:

- Authentication or authorization
- Input validation
- CORS
- WebSocket connection handling

must include tests and an explanation of the security impact.

## License

By contributing, you agree that your code will be released under the project's MIT license.
