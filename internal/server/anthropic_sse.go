package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

// AnthropicSSEWriter writes Anthropic-style SSE events with named event types.
// Unlike OpenAI SSE which only uses "data:", Anthropic uses "event: <type>\ndata: <json>\n\n".
type AnthropicSSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// NewAnthropicSSEWriter sets SSE headers and returns a writer.
func NewAnthropicSSEWriter(w http.ResponseWriter) *AnthropicSSEWriter {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	f, ok := w.(http.Flusher)
	if !ok {
		slog.Warn("response writer does not support flushing, SSE may buffer")
	}
	return &AnthropicSSEWriter{w: w, flusher: f}
}

// WriteEvent writes a named SSE event: "event: <eventType>\ndata: <json>\n\n".
func (s *AnthropicSSEWriter) WriteEvent(eventType string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", eventType, b)
	if err != nil {
		return err
	}
	if s.flusher != nil {
		s.flusher.Flush()
	}
	return nil
}
