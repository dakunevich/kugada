package config

import (
	"log/slog"
	"reflect"
	"testing"
)

func TestNormalizeBasePath(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/", ""},
		{"///", ""},
		{"kugada", "/kugada"},
		{"/kugada", "/kugada"},
		{"/kugada/", "/kugada"},
		{"/ops/kugada/", "/ops/kugada"},
	}

	for _, tc := range tests {
		if got := NormalizeBasePath(tc.in); got != tc.want {
			t.Errorf("NormalizeBasePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadDefaultsAndOverrides(t *testing.T) {
	t.Setenv("PORT", "9080")
	t.Setenv("METRICS_ENABLED", "false")
	t.Setenv("METRICS_ADDR", "127.0.0.1:9191")
	t.Setenv("BASE_PATH", "/kugada/")
	t.Setenv("WATCH_NAMESPACES", " prod , staging, prod , ")
	t.Setenv("ENABLE_ENDPOINTSLICES", "false")
	t.Setenv("LOG_LEVEL", "debug")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Port != 9080 {
		t.Errorf("Port = %d, want 9080", cfg.Port)
	}
	if cfg.MetricsEnabled {
		t.Errorf("MetricsEnabled = true, want false")
	}
	if cfg.MetricsAddr != "127.0.0.1:9191" {
		t.Errorf("MetricsAddr = %q, want 127.0.0.1:9191", cfg.MetricsAddr)
	}
	if cfg.BasePath != "/kugada" {
		t.Errorf("BasePath = %q, want /kugada", cfg.BasePath)
	}
	wantNS := []string{"prod", "staging"}
	if !reflect.DeepEqual(cfg.WatchNamespaces, wantNS) {
		t.Errorf("WatchNamespaces = %v, want %v", cfg.WatchNamespaces, wantNS)
	}
	if cfg.EnableEndpointSlices {
		t.Errorf("EnableEndpointSlices = true, want false")
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	t.Setenv("PORT", "not-a-port")
	if _, err := Load(); err == nil {
		t.Fatal("Load() expected error for invalid PORT, got nil")
	}
}
