package config

import (
	"flag"
	"fmt"
	"os"
	"time"
)

// Config groups all monitor configuration parameters.
type Config struct {
	Upstream             string
	Bind                 string
	Dashboard            string
	Threshold            float64
	MaxHistory           int
	DefaultContextLength int
	AuthToken            string
	CertFile             string
	KeyFile              string
	NoOpen               bool
	Transparent          bool
	ShowVersion          bool
	SkipLocalhostAuth    bool
}

// Default constants and operational limits.
const (
	DefaultProxyBind     = "127.0.0.1:9090"
	DefaultDashboardBind = "127.0.0.1:9091"
	DefaultUpstream      = "http://localhost:11434"
	DefaultThreshold     = 85.0
	DefaultMaxHistory    = 100
	DefaultContextLength = 4096

	MaxRequestBodySize = 1 << 20 // 1 MiB
	MaxWSClients       = 100
	WSReadTimeout      = 60 * time.Second
	HTTPClientTimeout  = 10 * time.Second
)

// envOrFlag returns the environment variable value if it exists; otherwise it
// returns the default value.
func envOrFlag(envKey, defaultValue string) string {
	if v := os.Getenv(envKey); v != "" {
		return v
	}
	return defaultValue
}

// envBoolOrFlag interprets an environment variable as a boolean.
func envBoolOrFlag(envKey string, defaultValue bool) bool {
	v := os.Getenv(envKey)
	if v == "" {
		return defaultValue
	}
	return v == "1" || v == "true" || v == "yes"
}

// RegisterFlags registers the flags in the provided FlagSet and returns the
// resolved configuration (flags > env > defaults).
func RegisterFlags(fs *flag.FlagSet) *Config {
	cfg := &Config{}

	fs.StringVar(&cfg.Upstream, "upstream", envOrFlag("OLLAMA_MONITOR_UPSTREAM", DefaultUpstream), "URL of the real Ollama server (upstream)")
	fs.StringVar(&cfg.Bind, "bind", envOrFlag("OLLAMA_MONITOR_BIND", DefaultProxyBind), "Address where the proxy listens")
	fs.StringVar(&cfg.Dashboard, "dashboard", envOrFlag("OLLAMA_MONITOR_DASHBOARD", DefaultDashboardBind), "Address where the web dashboard listens")
	fs.Float64Var(&cfg.Threshold, "threshold", DefaultThreshold, "Alert threshold (% of context usage)")
	fs.IntVar(&cfg.MaxHistory, "history", DefaultMaxHistory, "Maximum number of requests kept in history")
	fs.IntVar(&cfg.DefaultContextLength, "default-context-length", DefaultContextLength, "Default context length when /api/ps does not report it")
	fs.StringVar(&cfg.AuthToken, "auth-token", os.Getenv("OLLAMA_MONITOR_AUTH_TOKEN"), "Authentication token (if not provided, a random one is generated)")
	fs.StringVar(&cfg.CertFile, "cert", "", "TLS certificate file (for HTTPS)")
	fs.StringVar(&cfg.KeyFile, "key", "", "TLS private key file (for HTTPS)")
	fs.BoolVar(&cfg.NoOpen, "no-open", envBoolOrFlag("OLLAMA_MONITOR_NO_OPEN", false), "Do not open the browser automatically")
	fs.BoolVar(&cfg.Transparent, "transparent", envBoolOrFlag("OLLAMA_MONITOR_TRANSPARENT", false), "Transparent mode: bind=:11434 (intercepts all Ollama traffic)")
	fs.BoolVar(&cfg.SkipLocalhostAuth, "skip-localhost-auth", envBoolOrFlag("OLLAMA_MONITOR_SKIP_LOCALHOST_AUTH", false), "Skip authentication for requests originating from 127.0.0.1 or ::1")
	fs.BoolVar(&cfg.ShowVersion, "version", false, "Show version and exit")

	return cfg
}

// ApplyTransparent adjusts bind and upstream when transparent mode is enabled.
func (c *Config) ApplyTransparent() {
	if c.Transparent {
		c.Bind = ":11434"
		if c.Upstream == DefaultUpstream {
			c.Upstream = "http://localhost:11435"
		}
	}
}

// Validate checks that the configuration is valid.
func (c *Config) Validate() error {
	if c.Threshold <= 0 || c.Threshold > 100 {
		return fmt.Errorf("threshold must be between 0 and 100")
	}
	if c.MaxHistory <= 0 {
		return fmt.Errorf("history must be greater than 0")
	}
	if c.DefaultContextLength <= 0 {
		return fmt.Errorf("default-context-length must be greater than 0")
	}
	if (c.CertFile != "") != (c.KeyFile != "") {
		return fmt.Errorf("both --cert and --key must be provided, or neither")
	}
	return nil
}
