package server

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
)

const debugBodyLimit = 4096

func debugRequestMiddleware(enabled bool, next http.Handler) http.Handler {
	if !enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attrs := []slog.Attr{
			slog.String("method", r.Method),
			slog.String("url", r.URL.String()),
			slog.String("proto", r.Proto),
			slog.String("remote", r.RemoteAddr),
			slog.Int64("content_length", r.ContentLength),
		}

		// Headers — sorted for deterministic output, sensitive values masked.
		keys := make([]string, 0, len(r.Header))
		for k := range r.Header {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		hdrs := make([]string, 0, len(keys))
		for _, k := range keys {
			v := strings.Join(r.Header[k], ", ")
			if isSensitiveHeader(k) && len(v) > 8 {
				v = v[:8] + "..."
			}
			hdrs = append(hdrs, k+": "+v)
		}
		attrs = append(attrs, slog.String("headers", strings.Join(hdrs, "; ")))

		// Body snapshot (restore for downstream handlers).
		if r.Body != nil && r.ContentLength != 0 {
			body, _ := io.ReadAll(io.LimitReader(r.Body, debugBodyLimit))
			// Restore the body so downstream handlers can read it.
			remaining, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(append(body, remaining...)))
			attrs = append(attrs, slog.String("body", string(body)))
		}

		slog.LogAttrs(r.Context(), slog.LevelInfo, "debug_request", attrs...)
		next.ServeHTTP(w, r)
	})
}

func isSensitiveHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "x-api-key", "cookie", "set-cookie":
		return true
	}
	return false
}
