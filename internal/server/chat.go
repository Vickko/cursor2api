package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"cursor2api/internal/openai"
	"cursor2api/internal/protocol"

	"github.com/google/uuid"
)

const maxRequestBodySize = 10 << 20 // 10 MB

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)

	var req openai.ChatCompletionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}

	authToken, ok := s.resolveAuthToken(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Missing or unconfigured auth token"})
		return
	}

	if len(req.Messages) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Messages should be a non-empty array"})
		return
	}

	// Agent mode: dispatch to agent handler
	agentMode := len(req.Tools) > 0
	if agentMode {
		s.handleAgentChat(w, r, req, authToken)
		return
	}

	// Non-agent mode
	s.handleNonAgentChat(r.Context(), w, req, authToken)
}

func (s *Server) handleNonAgentChat(ctx context.Context, w http.ResponseWriter, req openai.ChatCompletionRequest, authToken string) {
	// Build protobuf request body
	messages := make([]protocol.SimpleMessage, len(req.Messages))
	for i, m := range req.Messages {
		messages[i] = protocol.SimpleMessage{Role: m.Role, Content: m.Content}
	}

	body, compressed, err := protocol.BuildChatRequest(messages, req.Model, false, nil)
	if err != nil {
		slog.Error("build request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to build request"})
		return
	}

	var extra map[string]string
	if compressed {
		extra = map[string]string{"connect-content-encoding": "gzip"}
	}
	resp, err := s.doStreamRequest(ctx, authToken, body, extra)
	if err != nil {
		slog.Error("cursor request failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Failed to connect to Cursor API"})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		errBody, _ := io.ReadAll(resp.Body)
		writeJSON(w, resp.StatusCode, map[string]string{"error": resp.Status, "details": string(errBody)})
		return
	}

	if req.Stream {
		s.streamResponse(w, resp.Body, req.Model)
	} else {
		s.nonStreamResponse(w, resp.Body, req.Model)
	}
}

// parsedFrame holds the processed content from a single response frame.
type parsedFrame struct {
	Content  string // combined thinking + text with tags
	ErrorMsg string // non-empty if this was a JSON error frame
}

// processFrame processes a single protocol frame through the thinking wrapper.
// Returns nil if the frame should be skipped.
func processFrame(f protocol.Frame, tw *thinkingWrapper) *parsedFrame {
	if f.IsJSONFrame() {
		if errMsg := protocol.ExtractJSONError(f); errMsg != "" {
			return &parsedFrame{ErrorMsg: errMsg}
		}
		return nil
	}

	data, derr := protocol.DecompressFrame(f)
	if derr != nil {
		return nil
	}

	parsed := protocol.ParseResponse(data)
	content := tw.Wrap(parsed.Thinking, parsed.Text)
	if content == "" {
		return nil
	}
	return &parsedFrame{Content: content}
}

// readAllFrames reads ConnectRPC frames from body, calling fn for each one.
// If fn returns false, iteration stops early. Returns the first read error
// (excluding io.EOF), or nil.
func readAllFrames(body io.Reader, fn func(protocol.Frame) bool) error {
	buf := make([]byte, 64*1024)
	var frameBuf []byte
	for {
		n, err := body.Read(buf)
		if n > 0 {
			frameBuf = append(frameBuf, buf[:n]...)
			frames, remaining := protocol.ParseFrames(frameBuf)
			frameBuf = remaining
			for _, f := range frames {
				if !fn(f) {
					return nil
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *Server) streamResponse(w http.ResponseWriter, body io.Reader, model string) {
	sse := NewSSEWriter(w)
	responseID := "chatcmpl-" + uuid.New().String()
	tw := &thinkingWrapper{}

	if err := readAllFrames(body, func(f protocol.Frame) bool {
		pf := processFrame(f, tw)
		if pf == nil {
			return true
		}
		if pf.ErrorMsg != "" {
			sse.WriteError(pf.ErrorMsg)
			return true
		}
		chunk := openai.ChatCompletionChunk{
			ID:      responseID,
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   model,
			Choices: []openai.Choice{{
				Index: 0,
				Delta: &openai.Delta{Content: pf.Content},
			}},
		}
		return sse.WriteEvent(chunk) == nil
	}); err != nil {
		slog.Error("stream read error", "err", err)
		sse.WriteError("Stream processing error")
	}

	stop := "stop"
	sse.WriteEvent(openai.ChatCompletionChunk{
		ID:      responseID,
		Object:  "chat.completion.chunk",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []openai.Choice{{
			Index:        0,
			Delta:        &openai.Delta{},
			FinishReason: &stop,
		}},
	})
	sse.WriteDone()
}

func (s *Server) nonStreamResponse(w http.ResponseWriter, body io.Reader, model string) {
	tw := &thinkingWrapper{}
	var content string

	readAllFrames(body, func(f protocol.Frame) bool {
		pf := processFrame(f, tw)
		if pf == nil {
			return true
		}
		if pf.ErrorMsg != "" {
			slog.Error("cursor API error", "msg", pf.ErrorMsg)
			content = "Error: " + pf.ErrorMsg
			return true
		}
		content += pf.Content
		return true
	})

	stop := "stop"
	var contentPtr *string
	if content != "" {
		contentPtr = &content
	}

	writeJSON(w, http.StatusOK, openai.ChatCompletionResponse{
		ID:      "chatcmpl-" + uuid.New().String(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []openai.Choice{{
			Index: 0,
			Message: &openai.ResponseMessage{
				Role:    "assistant",
				Content: contentPtr,
			},
			FinishReason: &stop,
		}},
	})
}

func (s *Server) doStreamRequest(ctx context.Context, authToken string, body []byte, extra map[string]string) (*http.Response, error) {
	return s.chatClient.DoStreamRequest(ctx, authToken, body, extra)
}
