package config

import (
	"log/slog"
	"os"
	"strconv"
)

type Config struct {
	Port         int
	ProxyEnabled bool
	ProxyURL     string
	DefaultToken string // from CURSOR_TOKEN env or auto-acquired at startup
	DebugRequest bool
}

func Load() *Config {
	c := &Config{
		Port:         3010,
		ProxyEnabled: os.Getenv("PROXY_ENABLED") == "true" || os.Getenv("PROXY_ENABLED") == "1",
		DebugRequest: os.Getenv("DEBUG_REQUEST") == "true" || os.Getenv("DEBUG_REQUEST") == "1",
		ProxyURL:     envOr("HTTP_PROXY", envOr("HTTPS_PROXY", "http://127.0.0.1:7890")),
		DefaultToken: os.Getenv("CURSOR_TOKEN"),
	}

	if v := os.Getenv("PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.Port = n
		} else {
			slog.Warn("invalid PORT value, using default", "value", v, "default", c.Port)
		}
	}
	// PROXY_URL overrides HTTP_PROXY/HTTPS_PROXY
	if v := os.Getenv("PROXY_URL"); v != "" {
		c.ProxyURL = v
	}
	return c
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

