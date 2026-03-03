package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"cursor2api/internal/config"
	"cursor2api/internal/cursor"
)

// ChatClient abstracts the Cursor API for testability.
type ChatClient interface {
	DoStreamRequest(ctx context.Context, authToken string, body []byte, extra map[string]string) (*http.Response, error)
	OpenBidiStream(ctx context.Context, authToken string, body []byte, extra map[string]string) (*cursor.BidiStream, error)
	FetchModels(authToken string) ([]byte, int, error)
}

// CursorClient wraps the HTTP/2 client for Cursor API calls.
type CursorClient struct {
	httpClient *http.Client
}

func NewCursorClient(proxyURL string) *CursorClient {
	return &CursorClient{
		httpClient: cursor.NewHTTP2Client(proxyURL),
	}
}

func (c *CursorClient) DoStreamRequest(ctx context.Context, authToken string, body []byte, extra map[string]string) (*http.Response, error) {
	return cursor.DoStreamRequest(ctx, c.httpClient, authToken, body, extra)
}

func (c *CursorClient) OpenBidiStream(ctx context.Context, authToken string, body []byte, extra map[string]string) (*cursor.BidiStream, error) {
	return cursor.OpenBidiStream(ctx, c.httpClient, authToken, body, extra)
}

func (c *CursorClient) FetchModels(authToken string) ([]byte, int, error) {
	return cursor.FetchModels(c.httpClient, authToken)
}

// Server holds the HTTP server state.
type Server struct {
	mux        *http.ServeMux
	chatClient ChatClient
	cfg        *config.Config
	sessions   *SessionManager
}

// New creates a configured Server with all routes registered.
func New(cfg *config.Config) http.Handler {
	proxyURL := ""
	if cfg.ProxyEnabled {
		proxyURL = cfg.ProxyURL
	}

	s := &Server{
		mux:        http.NewServeMux(),
		chatClient: NewCursorClient(proxyURL),
		cfg:        cfg,
		sessions:   NewSessionManager(),
	}

	// Routes
	s.mux.HandleFunc("GET /health", handleHealth)
	s.mux.HandleFunc("GET /v1/models", s.handleModels)
	s.mux.HandleFunc("POST /v1/chat/completions", s.handleChatCompletions)
	s.mux.HandleFunc("POST /v1/messages", s.handleMessages)

	return loggingMiddleware(debugRequestMiddleware(cfg.DebugRequest, s.mux))
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}

// statusRecorder wraps http.ResponseWriter to capture the response status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush delegates to the underlying writer so SSE streaming works correctly.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration", time.Since(start).String(),
		)
	})
}
