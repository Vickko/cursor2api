package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

// SSEWriter wraps an http.ResponseWriter for Server-Sent Events streaming.
type SSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// NewSSEWriter sets the appropriate headers and returns an SSEWriter.
// Logs a warning if the ResponseWriter does not support flushing.
func NewSSEWriter(w http.ResponseWriter) *SSEWriter {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	f, ok := w.(http.Flusher)
	if !ok {
		slog.Warn("response writer does not support flushing, SSE may buffer")
	}
	return &SSEWriter{w: w, flusher: f}
}

// WriteEvent marshals data as JSON and writes it as an SSE data event.
func (s *SSEWriter) WriteEvent(data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.w, "data: %s\n\n", b)
	if err != nil {
		return err
	}
	if s.flusher != nil {
		s.flusher.Flush()
	}
	return nil
}

// WriteDone sends the final [DONE] event.
func (s *SSEWriter) WriteDone() {
	fmt.Fprint(s.w, "data: [DONE]\n\n")
	if s.flusher != nil {
		s.flusher.Flush()
	}
}

// WriteError writes an error event.
func (s *SSEWriter) WriteError(msg string) {
	b, _ := json.Marshal(map[string]string{"error": msg})
	fmt.Fprintf(s.w, "data: %s\n\n", b)
	if s.flusher != nil {
		s.flusher.Flush()
	}
}
