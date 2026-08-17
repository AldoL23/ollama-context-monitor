package config

import (
	"flag"
	"os"
	"testing"
)

func TestRegisterFlagsDefaults(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg := RegisterFlags(fs)
	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	if cfg.Upstream != DefaultUpstream {
		t.Errorf("upstream = %q, want %q", cfg.Upstream, DefaultUpstream)
	}
	if cfg.Bind != DefaultProxyBind {
		t.Errorf("bind = %q, want %q", cfg.Bind, DefaultProxyBind)
	}
	if cfg.Dashboard != DefaultDashboardBind {
		t.Errorf("dashboard = %q, want %q", cfg.Dashboard, DefaultDashboardBind)
	}
}

func TestRegisterFlagsEnvOverride(t *testing.T) {
	os.Setenv("OLLAMA_MONITOR_UPSTREAM", "http://example.com:11434")
	os.Setenv("OLLAMA_MONITOR_BIND", "127.0.0.1:8888")
	os.Setenv("OLLAMA_MONITOR_SKIP_LOCALHOST_AUTH", "true")
	defer os.Unsetenv("OLLAMA_MONITOR_UPSTREAM")
	defer os.Unsetenv("OLLAMA_MONITOR_BIND")
	defer os.Unsetenv("OLLAMA_MONITOR_SKIP_LOCALHOST_AUTH")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg := RegisterFlags(fs)
	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	if cfg.Upstream != "http://example.com:11434" {
		t.Errorf("upstream = %q, want %q", cfg.Upstream, "http://example.com:11434")
	}
	if cfg.Bind != "127.0.0.1:8888" {
		t.Errorf("bind = %q, want %q", cfg.Bind, "127.0.0.1:8888")
	}
	if !cfg.SkipLocalhostAuth {
		t.Error("SkipLocalhostAuth should be true")
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     *Config
		wantErr bool
	}{
		{
			name: "valid",
			cfg: &Config{
				Threshold:            85,
				MaxHistory:           100,
				DefaultContextLength: 4096,
			},
		},
		{
			name: "threshold too high",
			cfg: &Config{
				Threshold:            101,
				MaxHistory:           100,
				DefaultContextLength: 4096,
			},
			wantErr: true,
		},
		{
			name: "invalid history",
			cfg: &Config{
				Threshold:            50,
				MaxHistory:           0,
				DefaultContextLength: 4096,
			},
			wantErr: true,
		},
		{
			name: "tls partial",
			cfg: &Config{
				Threshold:            50,
				MaxHistory:           100,
				DefaultContextLength: 4096,
				CertFile:             "cert.pem",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestApplyTransparent(t *testing.T) {
	cfg := &Config{
		Upstream:    DefaultUpstream,
		Bind:        DefaultProxyBind,
		Transparent: true,
	}
	cfg.ApplyTransparent()

	if cfg.Bind != ":11434" {
		t.Errorf("bind = %q, want :11434", cfg.Bind)
	}
	if cfg.Upstream != "http://localhost:11435" {
		t.Errorf("upstream = %q, want http://localhost:11435", cfg.Upstream)
	}
}
