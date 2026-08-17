.PHONY: build build-all test release clean

# Build for current platform
build:
	go build -o ollama-context-monitor .

# Cross-compile for all platforms (manual, without GoReleaser)
build-all:
	@echo "Building for linux/amd64..."
	@GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ollama-context-monitor-linux-amd64 .
	@echo "Building for linux/arm64..."
	@GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/ollama-context-monitor-linux-arm64 .
	@echo "Building for darwin/amd64..."
	@GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ollama-context-monitor-darwin-amd64 .
	@echo "Building for darwin/arm64..."
	@GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/ollama-context-monitor-darwin-arm64 .
	@echo "Building for windows/amd64..."
	@GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/ollama-context-monitor-windows-amd64.exe .
	@echo "Done. Binaries in dist/"

# Run tests
test:
	go test ./...

# Local release snapshot (requires goreleaser installed)
release:
	goreleaser release --snapshot --clean

# Clean build artifacts
clean:
	rm -rf dist/
	rm -f ollama-context-monitor ollama-context-monitor.exe
