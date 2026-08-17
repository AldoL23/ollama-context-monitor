# Ollama Context Monitor

[![Release](https://img.shields.io/github/v/release/AldoL23/ollama-context-monitor)](https://github.com/AldoL23/ollama-context-monitor/releases)
[![Go](https://img.shields.io/badge/go-1.23+-00ADD8?logo=go)](https://golang.org)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Real-time context usage monitor for Ollama models. A reverse proxy that intercepts traffic between clients and Ollama, measuring tokens, usage percentage, TPS, TTFT, and detecting reasoning blocks (`<think>`, `<thought>`).

```
Client (curl, ollama run, OpenWebUI)
    |
    v
[ollama-context-monitor :9090]  <-- measuring proxy
    |         \
    v          v
Ollama      Dashboard :9091 (WebSocket)
```

## Why this project?

This project was born from the need to know **when local models running through Ollama start losing context** and a conversation must be restarted or the model reloaded. As the context window fills up, model responses degrade and hallucinations become more likely, but Ollama does not expose this information in real time.

![Dashboard overview](docs/images/dashboard-overview.png)

By sitting between your client and Ollama, this monitor shows you the actual context usage for every turn, helping you to:

- Detect the precise moment when a model is about to run out of context.
- Understand the real limits of each model for the tasks you want to solve.
- Decide when to reset the conversation, switch to a model with a larger context, or adjust `num_ctx` in the Modelfile.

> **⚠️ Security notice**: This application requires Bearer token authentication for both the proxy and the dashboard. If no token is provided, a secure random token is generated on startup. Please read the [Security](#security) section before deploying.

## Table of contents

- [Installation](#installation)
- [Quick start](#quick-start)
- [Environment variables](#environment-variables)
- [Flags](#flags)
- [Security](#security)
- [Context length](#context-length)
- [OpenWebUI integration](#openwebui-integration)
- [Development](#development)
- [Screenshots](#screenshots)
- [License](#license)

## Installation

### Pre-compiled binary

Download the release for your operating system from [Releases](https://github.com/AldoL23/ollama-context-monitor/releases):

| Platform | File |
|---|---|
| Linux amd64 | `ollama-context-monitor_*_linux_amd64.tar.gz` |
| Linux arm64 | `ollama-context-monitor_*_linux_arm64.tar.gz` |
| macOS amd64 | `ollama-context-monitor_*_darwin_amd64.tar.gz` |
| macOS arm64 | `ollama-context-monitor_*_darwin_arm64.tar.gz` |
| macOS universal | `ollama-context-monitor_*_darwin_universal.tar.gz` |
| Windows amd64 | `ollama-context-monitor_*_windows_amd64.zip` |

Extract and run the binary. On Windows, double-click `ollama-context-monitor.exe` or use `start-proxy.bat`.

### With Go

```bash
go install github.com/AldoL23/ollama-context-monitor@latest
```

### Build from source

```bash
git clone https://github.com/AldoL23/ollama-context-monitor.git
cd ollama-context-monitor
go build -o ollama-context-monitor .
```

## Quick start

### 1. Verify Ollama is running

```bash
curl http://localhost:11434/api/tags
```

### 2. Start the monitor

```bash
./ollama-context-monitor
```

On startup, an authentication token will be printed to the console:

```
═══════════════════════════════════════════════
  Auth token (generated): a1b2c3d4...
═══════════════════════════════════════════════
```

> Store this token securely. All requests to the proxy and dashboard must include it.

The dashboard will open automatically in your browser. On Windows, double-click the `.exe`.

### 3. Send requests through the proxy

```bash
TOKEN="a1b2c3d4..."

# With curl
curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:9090/api/generate -d '{"model":"llama3.2","prompt":"hello"}'

# With ollama run
OLLAMA_HOST=http://127.0.0.1:9090 ollama run llama3.2

# With Python
import requests
resp = requests.post(
    "http://127.0.0.1:9090/api/generate",
    headers={"Authorization": "Bearer a1b2c3d4..."},
    json={"model": "llama3.2", "prompt": "What is gravity?"}
)
print(resp.json()["response"])
```

### 4. Use with `ollama run`

The Ollama CLI does not support custom `Authorization` headers. To keep using `ollama run` locally, start the monitor with `--skip-localhost-auth`:

```bash
./ollama-context-monitor --skip-localhost-auth
```

Then:

```bash
OLLAMA_HOST=http://127.0.0.1:9090 ollama run llama3.2
```

> **Security note**: `--skip-localhost-auth` allows any process running on the same machine to access the proxy and dashboard without a token. External requests still require the token. Use it only on trusted local machines.

### 5. Open the dashboard

Open `http://127.0.0.1:9091` in your browser. The dashboard uses WebSocket with automatic authentication when accessed from the same origin.

## Environment variables

All flags can also be set via environment variables. Flags take priority over environment variables.

| Variable | Description |
|---|---|
| `OLLAMA_MONITOR_AUTH_TOKEN` | Authentication token (if not provided, one is generated) |
| `OLLAMA_MONITOR_UPSTREAM` | URL of the real Ollama server |
| `OLLAMA_MONITOR_BIND` | Proxy listen address |
| `OLLAMA_MONITOR_DASHBOARD` | Dashboard listen address |
| `OLLAMA_MONITOR_NO_OPEN` | `1` or `true` to disable automatic browser opening |
| `OLLAMA_MONITOR_TRANSPARENT` | `1` or `true` for transparent mode |
| `OLLAMA_MONITOR_SKIP_LOCALHOST_AUTH` | `1` or `true` to skip auth for `127.0.0.1`/`::1` |

## Flags

| Flag | Default | Description |
|---|---|---|
| `--upstream` | `http://localhost:11434` | URL of the real Ollama server |
| `--bind` | `127.0.0.1:9090` | Proxy listen address |
| `--dashboard` | `127.0.0.1:9091` | Dashboard listen address |
| `--threshold` | `85` | Alert threshold (%) |
| `--default-context-length` | `4096` | Context length fallback |
| `--auth-token` | (generated) | Bearer authentication token |
| `--no-open` | `false` | Do not open browser automatically |
| `--version` | | Show version and exit |
| `--transparent` | `false` | Transparent mode (bind `:11434`) |
| `--skip-localhost-auth` | `false` | Skip auth for requests from `127.0.0.1`/`::1` |
| `--cert` | | TLS certificate file |
| `--key` | | TLS private key file |

## Security

This software is intended to run in **local environments or trusted networks**. The following security measures are applied by default:

- **Mandatory authentication**: All proxy and dashboard endpoints require a valid Bearer token.
- **Auto-generated secure token**: If not provided, a 256-bit secure random token is generated and shown in the console.
- **Local bind by default**: Both the proxy and dashboard bind to `127.0.0.1` by default.
- **Strict CORS**: Only local origins are allowed (`http://localhost:9091`, `http://127.0.0.1:9091`).
- **WebSocket client limit**: Maximum of 100 concurrent connections.
- **Constant-time comparison**: Tokens are validated using `crypto/subtle` to prevent timing attacks.
- **Model name validation**: Prevents injection through model names.
- **HTTP client timeouts**: Prevents hanging connections.

### Deployment recommendations

1. **Never expose the proxy or dashboard to the Internet without TLS.** Use `--cert` and `--key` or a reverse proxy such as Caddy/NGINX.
2. **Set a strong token** with `--auth-token` or `OLLAMA_MONITOR_AUTH_TOKEN`.
3. **In Docker/containers**, bind only to `127.0.0.1` or an internal network.
4. **In transparent mode**, ensure the real Ollama instance runs on a different port and only trusted users can access the machine.

## Context length

The monitor resolves the context length in this order:

1. **`/api/ps` `details.context_length`** - actual loaded context
2. **`/api/show` Modelfile -> `PARAMETER num_ctx`** - static configuration
3. **`--default-context-length`** - fallback (default 4096)

![Context usage progression](docs/images/context-usage-mid.png)

### Why the Modelfile matters

Ollama can load the same model with different context sizes. The theoretical maximum shown by `/api/show` does **not** necessarily match the real context window that Ollama is using in memory. To get precise, reliable measurements, the best approach is to customize the **Modelfile** for each model and explicitly set `PARAMETER num_ctx`.

When `num_ctx` is defined in the Modelfile, the monitor knows the exact context limit that Ollama will load, so the usage percentage, remaining tokens, and alerts are calculated from the real value instead of a generic fallback.

**Recommendation:** Define `PARAMETER num_ctx` in each Modelfile so the monitor always knows the exact context:

```bash
cat > MyModel.modelfile << 'EOF'
FROM deepseek-r1:1.5b
PARAMETER num_ctx 8192
EOF
ollama create my-deepseek -f MyModel.modelfile
```

## OpenWebUI integration

### 1. Point OpenWebUI to the proxy

```
Settings > Connections > Ollama API URL: http://host.docker.internal:9090
```

### 2. Configure the token

If authentication is enabled, configure OpenWebUI to send the `Authorization: Bearer <token>` header in requests to Ollama.

### 3. Install the plugin

1. Go to `Admin Panel > Functions > Create Function`
2. Name: `Context Monitor`
3. Copy the contents of `openwebui-plugin/context_monitor_filter.py`
4. Save and activate the filter in chat

> The OpenWebUI plugin also needs to send the token to the monitor's `/metrics` endpoint.

## Development

### Requirements

- Go 1.23+
- Ollama installed

### Build and run

```bash
go build -o ollama-context-monitor .
./ollama-context-monitor
```

### Run tests

```bash
go test ./...
```

### Manual cross-compile

```bash
make build-all
```

### Release with GoReleaser

```bash
# Install goreleaser
go install github.com/goreleaser/goreleaser/v2@latest

# Local snapshot release
goreleaser release --snapshot --clean

# Real release (push tag)
git tag v1.0.0
git push origin v1.0.0
```

## Changelog

See [CHANGELOG.md](CHANGELOG.md) for the full history.

## Screenshots

### Dashboard overview

![Dashboard overview](docs/images/dashboard-overview.png)

### Clean dashboard view

![Clean dashboard view](docs/images/dashboard-clean.png)

### Context usage progression

| Low usage | Mid usage | High usage |
|---|---|---|
| ![Low usage](docs/images/context-usage-low.png) | ![Mid usage](docs/images/context-usage-mid.png) | ![High usage](docs/images/context-usage-high.png) |

### Context alert

![Context alert](docs/images/context-usage-alert.png)

### History graph

![History graph](docs/images/history-graph.png)

## License

[MIT](LICENSE)
