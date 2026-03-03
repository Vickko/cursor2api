package config

import (
	"os"
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	saved := map[string]string{}
	for _, k := range []string{"PORT", "PROXY_URL", "PROXY_ENABLED", "HTTP_PROXY", "HTTPS_PROXY"} {
		saved[k] = os.Getenv(k)
		os.Unsetenv(k)
	}
	defer func() {
		for k, v := range saved {
			if v != "" {
				os.Setenv(k, v)
			} else {
				os.Unsetenv(k)
			}
		}
	}()

	cfg := Load()
	if cfg.Port != 3010 {
		t.Errorf("default port should be 3010, got %d", cfg.Port)
	}
	if cfg.ProxyEnabled {
		t.Error("proxy should be disabled by default")
	}
	if cfg.ProxyURL != "http://127.0.0.1:7890" {
		t.Errorf("proxy URL default should be 'http://127.0.0.1:7890', got %q", cfg.ProxyURL)
	}
}

func TestLoad_EnvOverrides(t *testing.T) {
	os.Setenv("PORT", "8080")
	os.Setenv("PROXY_URL", "http://proxy:1234")
	os.Setenv("PROXY_ENABLED", "true")
	defer func() {
		os.Unsetenv("PORT")
		os.Unsetenv("PROXY_URL")
		os.Unsetenv("PROXY_ENABLED")
	}()

	cfg := Load()
	if cfg.Port != 8080 {
		t.Errorf("port should be 8080, got %d", cfg.Port)
	}
	if cfg.ProxyURL != "http://proxy:1234" {
		t.Errorf("proxy URL: %q", cfg.ProxyURL)
	}
	if !cfg.ProxyEnabled {
		t.Error("proxy should be enabled")
	}
}

func TestLoad_InvalidPort(t *testing.T) {
	os.Setenv("PORT", "not-a-number")
	defer os.Unsetenv("PORT")

	cfg := Load()
	if cfg.Port != 3010 {
		t.Errorf("invalid port should fallback to default, got %d", cfg.Port)
	}
}

func TestLoad_ProxyEnabled_FalseValues(t *testing.T) {
	for _, val := range []string{"false", "0", "no", ""} {
		os.Setenv("PROXY_ENABLED", val)
		cfg := Load()
		if cfg.ProxyEnabled {
			t.Errorf("PROXY_ENABLED=%q should be false", val)
		}
	}
	os.Unsetenv("PROXY_ENABLED")
}
