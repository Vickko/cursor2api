package cursor

import (
	"strings"
	"testing"

	"cursor2api/internal/config"
)

func TestMakeHeaders_RequiredFields(t *testing.T) {
	headers := MakeHeaders("test-token")

	required := []string{
		"authorization",
		"connect-accept-encoding",
		"connect-protocol-version",
		"content-type",
		"user-agent",
		"x-amzn-trace-id",
		"x-client-key",
		"x-cursor-checksum",
		"x-cursor-client-version",
		"x-cursor-client-type",
		"x-cursor-client-os",
		"x-cursor-client-arch",
		"x-cursor-client-device-type",
		"x-cursor-config-version",
		"x-cursor-timezone",
		"x-ghost-mode",
		"x-request-id",
		"x-session-id",
	}

	for _, key := range required {
		if _, ok := headers[key]; !ok {
			t.Errorf("missing required header: %s", key)
		}
	}
}

func TestMakeHeaders_Authorization(t *testing.T) {
	headers := MakeHeaders("my-token")
	if headers["authorization"] != "Bearer my-token" {
		t.Errorf("authorization: %q", headers["authorization"])
	}
}

func TestMakeHeaders_ContentType(t *testing.T) {
	headers := MakeHeaders("token")
	if headers["content-type"] != "application/connect+proto" {
		t.Errorf("content-type: %q", headers["content-type"])
	}
}

func TestMakeHeaders_ConnectProtocol(t *testing.T) {
	headers := MakeHeaders("token")
	if headers["connect-protocol-version"] != "1" {
		t.Errorf("connect-protocol-version: %q", headers["connect-protocol-version"])
	}
	if headers["connect-accept-encoding"] != "gzip" {
		t.Errorf("connect-accept-encoding: %q", headers["connect-accept-encoding"])
	}
}

func TestMakeHeaders_UserAgent(t *testing.T) {
	headers := MakeHeaders("token")
	if headers["user-agent"] != config.CursorUserAgent {
		t.Errorf("user-agent: %q", headers["user-agent"])
	}
}

func TestMakeHeaders_GhostMode(t *testing.T) {
	headers := MakeHeaders("token")
	if headers["x-ghost-mode"] != "true" {
		t.Errorf("x-ghost-mode: %q", headers["x-ghost-mode"])
	}
}

func TestMakeHeaders_ClientVersion(t *testing.T) {
	headers := MakeHeaders("token")
	if headers["x-cursor-client-version"] != config.CursorClientVersion {
		t.Errorf("version: %q", headers["x-cursor-client-version"])
	}
}

func TestMakeHeaders_TraceID(t *testing.T) {
	headers := MakeHeaders("token")
	traceID := headers["x-amzn-trace-id"]
	if !strings.HasPrefix(traceID, "Root=") {
		t.Errorf("trace ID should start with 'Root=': %q", traceID)
	}
}

func TestMakeHeaders_SessionID_Deterministic(t *testing.T) {
	h1 := MakeHeaders("same-token")
	h2 := MakeHeaders("same-token")
	if h1["x-session-id"] != h2["x-session-id"] {
		t.Error("session ID should be deterministic for same token (UUID v5)")
	}
}

func TestMakeHeaders_RequestID_Unique(t *testing.T) {
	h1 := MakeHeaders("token")
	h2 := MakeHeaders("token")
	if h1["x-request-id"] == h2["x-request-id"] {
		t.Error("request ID should be unique per call (UUID v4)")
	}
}

func TestMakeModelsHeaders_RequiredFields(t *testing.T) {
	headers := MakeModelsHeaders("test-token")

	required := []string{
		"accept-encoding",
		"authorization",
		"connect-protocol-version",
		"content-type",
		"user-agent",
		"x-cursor-checksum",
		"x-cursor-client-version",
		"x-cursor-client-type",
		"x-cursor-client-os",
		"x-cursor-client-arch",
		"x-cursor-client-device-type",
		"x-cursor-config-version",
		"x-cursor-timezone",
		"x-ghost-mode",
		"Host",
	}

	for _, key := range required {
		if _, ok := headers[key]; !ok {
			t.Errorf("missing required header: %s", key)
		}
	}
}

func TestMakeModelsHeaders_ContentType(t *testing.T) {
	headers := MakeModelsHeaders("token")
	// Models endpoint uses "application/proto" not "application/connect+proto"
	if headers["content-type"] != "application/proto" {
		t.Errorf("content-type: %q", headers["content-type"])
	}
}

func TestMakeModelsHeaders_Host(t *testing.T) {
	headers := MakeModelsHeaders("token")
	if headers["Host"] != CursorHost {
		t.Errorf("Host: %q", headers["Host"])
	}
}

func TestMakeModelsHeaders_NoConnectAcceptEncoding(t *testing.T) {
	headers := MakeModelsHeaders("token")
	// Models uses standard accept-encoding, not connect-accept-encoding
	if _, ok := headers["connect-accept-encoding"]; ok {
		t.Error("models headers should not have connect-accept-encoding")
	}
	if headers["accept-encoding"] != "gzip" {
		t.Errorf("accept-encoding: %q", headers["accept-encoding"])
	}
}

func TestConstants(t *testing.T) {
	if CursorHost != "api2.cursor.sh" {
		t.Errorf("CursorHost: %q", CursorHost)
	}
	if config.CursorUserAgent != "connect-es/1.6.1" {
		t.Errorf("CursorUserAgent: %q", config.CursorUserAgent)
	}
	if config.CursorClientVersion == "" {
		t.Error("CursorClientVersion should not be empty")
	}
}
