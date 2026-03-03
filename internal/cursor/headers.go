package cursor

import (
	"runtime"
	"time"

	"cursor2api/internal/config"

	"github.com/google/uuid"
)

const CursorHost = config.CursorAPIHost

// baseHeaders returns the shared header fields common to all Cursor API requests.
func baseHeaders(authToken string) map[string]string {
	return map[string]string{
		"authorization":                "Bearer " + authToken,
		"user-agent":                   config.CursorUserAgent,
		"x-cursor-checksum":            GenerateChecksum(authToken),
		"x-cursor-client-version":      config.CursorClientVersion,
		"x-cursor-client-type":         "ide",
		"x-cursor-client-os":           runtime.GOOS,
		"x-cursor-client-arch":         runtime.GOARCH,
		"x-cursor-client-device-type":  "desktop",
		"x-cursor-config-version":      uuid.New().String(),
		"x-cursor-timezone":            timezone(),
		"x-ghost-mode":                 "true",
	}
}

// MakeHeaders generates all required HTTP headers for Cursor API streaming requests.
func MakeHeaders(authToken string) map[string]string {
	h := baseHeaders(authToken)
	h["connect-accept-encoding"] = "gzip"
	h["connect-protocol-version"] = "1"
	h["content-type"] = "application/connect+proto"
	h["x-amzn-trace-id"] = "Root=" + uuid.New().String()
	h["x-client-key"] = HashedHex(authToken, "")
	h["x-request-id"] = uuid.New().String()
	h["x-session-id"] = uuidV5DNS(authToken)
	return h
}

// MakeModelsHeaders generates headers for the AvailableModels endpoint.
func MakeModelsHeaders(authToken string) map[string]string {
	h := baseHeaders(authToken)
	h["accept-encoding"] = "gzip"
	h["connect-protocol-version"] = "1"
	h["content-type"] = "application/proto"
	h["Host"] = CursorHost
	return h
}

func timezone() string {
	name, _ := time.Now().Zone()
	// Try to get IANA timezone
	if tz := time.Now().Location().String(); tz != "Local" {
		return tz
	}
	return name
}

// uuidV5DNS generates a UUID v5 using the DNS namespace (matching Node's uuid.v5(token, uuid.DNS)).
func uuidV5DNS(input string) string {
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(input)).String()
}
