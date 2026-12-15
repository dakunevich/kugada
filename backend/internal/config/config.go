// Package config loads and validates runtime environment configuration for Kugada.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port                 int
	MetricsEnabled       bool
	MetricsAddr          string
	BasePath             string
	WatchNamespaces      []string
	EnableEndpointSlices bool
	Kubeconfig           string
	LogLevel             slog.Level
}

// Load parses environment variables into Config with sensible production defaults.
func Load() (Config, error) {
	cfg := Config{
		Port:                 8080,
		MetricsEnabled:       true,
		MetricsAddr:          ":9090",
		BasePath:             "",
		WatchNamespaces:      nil,
		EnableEndpointSlices: true,
		Kubeconfig:           strings.TrimSpace(os.Getenv("KUBECONFIG")),
		LogLevel:             slog.LevelInfo,
	}

	if v := strings.TrimSpace(os.Getenv("PORT")); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("invalid PORT %q: must be 1..65535", v)
		}
		cfg.Port = port
	}

	if v := strings.TrimSpace(os.Getenv("METRICS_ENABLED")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid METRICS_ENABLED %q: %w", v, err)
		}
		cfg.MetricsEnabled = b
	}

	if v := strings.TrimSpace(os.Getenv("METRICS_ADDR")); v != "" {
		cfg.MetricsAddr = v
	}

	if v := strings.TrimSpace(os.Getenv("BASE_PATH")); v != "" {
		cfg.BasePath = NormalizeBasePath(v)
	}

	if v := strings.TrimSpace(os.Getenv("WATCH_NAMESPACES")); v != "" {
		parts := strings.Split(v, ",")
		ns := make([]string, 0, len(parts))
		seen := make(map[string]struct{}, len(parts))
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; ok {
				continue
			}
			seen[trimmed] = struct{}{}
			ns = append(ns, trimmed)
		}
		cfg.WatchNamespaces = ns
	}

	if v := strings.TrimSpace(os.Getenv("ENABLE_ENDPOINTSLICES")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid ENABLE_ENDPOINTSLICES %q: %w", v, err)
		}
		cfg.EnableEndpointSlices = b
	}

	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		lvl, err := parseLogLevel(v)
		if err != nil {
			return Config{}, err
		}
		cfg.LogLevel = lvl
	}

	return cfg, nil
}

// NormalizeBasePath returns "" for root, or "/prefix" without trailing slash.
func NormalizeBasePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	trimmed = "/" + strings.Trim(trimmed, "/")
	if trimmed == "/" {
		return ""
	}
	return trimmed
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid LOG_LEVEL %q", raw)
	}
}
