package main

import (
	"flag"
	"fmt"
	"github.com/AldoL23/ollama-context-monitor/dashboard"
	"github.com/AldoL23/ollama-context-monitor/internal/auth"
	"github.com/AldoL23/ollama-context-monitor/internal/config"
	"github.com/AldoL23/ollama-context-monitor/monitor"
	"github.com/AldoL23/ollama-context-monitor/proxy"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	cfg := config.RegisterFlags(flag.CommandLine)
	flag.Parse()

	if cfg.ShowVersion {
		fmt.Printf("ollama-context-monitor %s (commit: %s, built: %s)\n", version, commit, date)
		os.Exit(0)
	}

	if err := cfg.Validate(); err != nil {
		slog.Error("configuración inválida", "error", err)
		os.Exit(1)
	}

	cfg.ApplyTransparent()

	token := auth.FromString(cfg.AuthToken)
	generated := false
	if !token.IsSet() {
		gen, err := auth.NewRandom()
		if err != nil {
			slog.Error("error generating authentication token", "error", err)
			os.Exit(1)
		}
		token = gen
		cfg.AuthToken = token.String()
		generated = true
	}

	mon := monitor.New(cfg.Upstream, cfg.Threshold, cfg.MaxHistory, cfg.DefaultContextLength)

	p, err := proxy.New(cfg.Upstream, mon, token, cfg.SkipLocalhostAuth)
	if err != nil {
		slog.Error("error creating proxy", "error", err)
		os.Exit(1)
	}

	dash := dashboard.New(mon, cfg.Bind, cfg.Transparent, token, cfg.SkipLocalhostAuth)
	go dash.Start(cfg.Dashboard)

	printStartup(cfg, token, generated)

	if !cfg.NoOpen {
		protocol := "http"
		if cfg.CertFile != "" && cfg.KeyFile != "" {
			protocol = "https"
		}
		go openBrowser(protocol + "://" + cfg.Dashboard)
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-shutdown
		slog.Info("shutting down")
		dash.Stop()
		mon.Stop()
		os.Exit(0)
	}()

	if cfg.CertFile != "" && cfg.KeyFile != "" {
		slog.Info("starting TLS proxy", "addr", "https://"+cfg.Bind)
		if err := http.ListenAndServeTLS(cfg.Bind, cfg.CertFile, cfg.KeyFile, p); err != nil {
			slog.Error("proxy server error", "error", err)
			os.Exit(1)
		}
	} else {
		slog.Info("starting proxy", "addr", "http://"+cfg.Bind)
		if err := http.ListenAndServe(cfg.Bind, p); err != nil {
			slog.Error("proxy server error", "error", err)
			os.Exit(1)
		}
	}
}

func printStartup(cfg *config.Config, token auth.Token, generated bool) {
	fmt.Printf("═══════════════════════════════════════════════\n")
	fmt.Printf("  OLLAMA CONTEXT MONITOR %s\n", version)
	fmt.Printf("═══════════════════════════════════════════════\n")
	fmt.Printf("  Bind:      http://%s\n", cfg.Bind)
	fmt.Printf("  Upstream:  %s\n", cfg.Upstream)
	fmt.Printf("  Dashboard: http://%s\n", cfg.Dashboard)
	fmt.Printf("  Context:   %d tokens (default; uses /api/ps when reported)\n", cfg.DefaultContextLength)
	fmt.Printf("  Threshold: %.0f%%\n", cfg.Threshold)
	if cfg.Transparent {
		fmt.Printf("  Mode:      TRANSPARENT (intercepts all Ollama traffic)\n")
	}
	fmt.Printf("═══════════════════════════════════════════════\n")
	if generated {
		fmt.Printf("  Auth token (generated): %s\n", token.String())
		fmt.Printf("  Store this token securely.\n")
	} else {
		fmt.Printf("  Auth token: %s\n", token.String())
	}
	if cfg.SkipLocalhostAuth {
		fmt.Printf("  Security:  localhost auth skipped (127.0.0.1 / ::1)\n")
	}
	fmt.Printf("═══════════════════════════════════════════════\n\n")

	if cfg.Transparent {
		fmt.Printf("TRANSPARENT MODE: if Ollama is running on :11434,\n")
		fmt.Printf("  move it to another port first:\n")
		fmt.Printf("    sudo systemctl stop ollama\n")
		fmt.Printf("    OLLAMA_HOST=:11435 ollama serve &\n\n")
	} else {
		fmt.Printf("Use the proxy as if it were Ollama:\n")
		fmt.Printf("  curl -H \"Authorization: Bearer %s\" http://%s/api/generate -d '{\"model\":\"llama3.2\",\"prompt\":\"hello\"}'\n\n", token.String(), cfg.Bind)
	}
}

func openBrowser(url string) {
	time.Sleep(1500 * time.Millisecond)

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return
	}
	cmd.Start()
}
