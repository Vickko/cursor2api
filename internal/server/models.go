package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	pb "cursor2api/gen/cursorpb"
	"cursor2api/internal/cursor"
	"cursor2api/internal/openai"

	"google.golang.org/protobuf/proto"
)

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	authToken, ok := s.resolveAuthToken(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Missing or unconfigured auth token"})
		return
	}

	data, status, err := s.chatClient.FetchModels(authToken)
	if err != nil {
		slog.Error("fetch models failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Internal server error"})
		return
	}

	if status != 200 {
		writeJSON(w, status, map[string]string{"error": string(data)})
		return
	}

	resp := &pb.AvailableModelsResponse{}
	if err := proto.Unmarshal(data, resp); err != nil {
		slog.Error("decode models failed", "err", err, "body", string(data))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": string(data)})
		return
	}

	now := time.Now().UnixMilli()
	seen := make(map[string]bool)
	var entries []openai.ModelEntry

	// Models (field 2) has richer info
	for _, m := range resp.Models {
		seen[m.Name] = true
		entries = append(entries, openai.ModelEntry{
			ID:      m.Name,
			Created: now,
			Object:  "model",
			OwnedBy: "cursor",
		})
	}
	// ModelNames (field 1) may have additional model names
	for _, name := range resp.ModelNames {
		if !seen[name] {
			seen[name] = true
			entries = append(entries, openai.ModelEntry{
				ID:      name,
				Created: now,
				Object:  "model",
				OwnedBy: "cursor",
			})
		}
	}

	writeJSON(w, http.StatusOK, openai.ModelsResponse{
		Object: "list",
		Data:   entries,
	})
}

func extractAuthToken(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return "", false
	}
	key := cursor.PickRandomKey(token)
	return cursor.StripToken(key), true
}

// resolveAuthToken returns a token from the request header, falling back to the
// server's default token if configured.
func (s *Server) resolveAuthToken(r *http.Request) (string, bool) {
	if token, ok := extractAuthToken(r); ok {
		return token, true
	}
	// Anthropic SDK sends auth via x-api-key header
	if apiKey := r.Header.Get("x-api-key"); apiKey != "" {
		key := cursor.PickRandomKey(apiKey)
		return cursor.StripToken(key), true
	}
	if s.cfg.DefaultToken != "" {
		key := cursor.PickRandomKey(s.cfg.DefaultToken)
		return cursor.StripToken(key), true
	}
	return "", false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
