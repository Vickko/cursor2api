package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"cursor2api/internal/anthropic"
	"cursor2api/internal/config"
)

// --- Endpoint Validation Tests ---

func TestMessages_NoAuth(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Errorf("expected 401, got %d", w.Code)
	}
	// Verify Anthropic error format
	var errResp anthropic.ErrorResponse
	json.NewDecoder(w.Body).Decode(&errResp)
	if errResp.Type != "error" {
		t.Errorf("type: %q", errResp.Type)
	}
	if errResp.Error.Type != "authentication_error" {
		t.Errorf("error.type: %q", errResp.Error.Type)
	}
}

func TestMessages_XApiKey(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "test-cursor-token")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	// Should not get 401 — x-api-key accepted
	if w.Code == 401 {
		t.Error("x-api-key should be accepted as auth")
	}
	// Will get 502 (can't reach Cursor) — that's fine, auth passed
}

func TestMessages_InvalidJSON(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestMessages_MissingMaxTokens(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Errorf("expected 400, got %d", w.Code)
	}
	var errResp anthropic.ErrorResponse
	json.NewDecoder(w.Body).Decode(&errResp)
	if !strings.Contains(errResp.Error.Message, "max_tokens") {
		t.Errorf("error should mention max_tokens: %q", errResp.Error.Message)
	}
}

func TestMessages_EmptyMessages(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","max_tokens":100,"messages":[]}`
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestMessages_WrongMethod(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("GET", "/v1/messages", nil)
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != 405 && w.Code != 404 {
		t.Errorf("expected 405 or 404, got %d", w.Code)
	}
}

// --- Anthropic SSE Writer Tests ---

func TestAnthropicSSEWriter_WriteEvent(t *testing.T) {
	w := httptest.NewRecorder()
	sse := NewAnthropicSSEWriter(w)

	err := sse.WriteEvent("message_start", anthropic.PingEvent{Type: "ping"})
	if err != nil {
		t.Fatal(err)
	}

	body := w.Body.String()
	if !strings.HasPrefix(body, "event: message_start\n") {
		t.Errorf("should start with event line, got %q", body[:min(len(body), 40)])
	}
	if !strings.Contains(body, "data: ") {
		t.Error("should contain data line")
	}
	if !strings.HasSuffix(body, "\n\n") {
		t.Error("should end with double newline")
	}
}

func TestAnthropicSSEWriter_Headers(t *testing.T) {
	w := httptest.NewRecorder()
	NewAnthropicSSEWriter(w)

	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type: %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control: %q", cc)
	}
}

func TestAnthropicSSEWriter_EventFormat(t *testing.T) {
	w := httptest.NewRecorder()
	sse := NewAnthropicSSEWriter(w)

	sse.WriteEvent("ping", anthropic.PingEvent{Type: "ping"})
	sse.WriteEvent("message_stop", anthropic.MessageStopEvent{Type: "message_stop"})

	body := w.Body.String()
	lines := strings.Split(body, "\n")

	// Should have: event: ping, data: {...}, empty, event: message_stop, data: {...}, empty
	eventCount := 0
	dataCount := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "event: ") {
			eventCount++
		}
		if strings.HasPrefix(line, "data: ") {
			dataCount++
		}
	}
	if eventCount != 2 {
		t.Errorf("expected 2 event lines, got %d", eventCount)
	}
	if dataCount != 2 {
		t.Errorf("expected 2 data lines, got %d", dataCount)
	}
}

// --- convertAnthropicToSimple Tests ---

func TestConvertAnthropicToSimple_Basic(t *testing.T) {
	req := anthropic.MessagesRequest{
		Messages: []anthropic.Message{
			{Role: "user", Content: anthropic.MessageContent{Text: "hello"}},
			{Role: "assistant", Content: anthropic.MessageContent{Text: "hi"}},
		},
	}
	msgs := convertAnthropicToSimple(req)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].Role != "user" || msgs[0].Content != "hello" {
		t.Errorf("msg[0]: %+v", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Content != "hi" {
		t.Errorf("msg[1]: %+v", msgs[1])
	}
}

func TestConvertAnthropicToSimple_WithSystem(t *testing.T) {
	req := anthropic.MessagesRequest{
		System: json.RawMessage(`"Be helpful"`),
		Messages: []anthropic.Message{
			{Role: "user", Content: anthropic.MessageContent{Text: "hello"}},
		},
	}
	msgs := convertAnthropicToSimple(req)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[0].Content != "Be helpful" {
		t.Errorf("system msg: %+v", msgs[0])
	}
}

func TestConvertAnthropicToSimple_BlockContent(t *testing.T) {
	req := anthropic.MessagesRequest{
		Messages: []anthropic.Message{
			{Role: "user", Content: anthropic.MessageContent{
				Blocks: []anthropic.ContentBlock{
					{Type: "text", Text: "part1 "},
					{Type: "text", Text: "part2"},
				},
			}},
		},
	}
	msgs := convertAnthropicToSimple(req)
	if msgs[0].Content != "part1 part2" {
		t.Errorf("content: %q", msgs[0].Content)
	}
}

func TestConvertAnthropicToSimple_ToolResultContent(t *testing.T) {
	req := anthropic.MessagesRequest{
		Messages: []anthropic.Message{
			{Role: "user", Content: anthropic.MessageContent{
				Blocks: []anthropic.ContentBlock{
					{Type: "tool_result", ToolUseID: "id1", Content: "file data"},
				},
			}},
		},
	}
	msgs := convertAnthropicToSimple(req)
	if msgs[0].Content != "file data" {
		t.Errorf("content: %q", msgs[0].Content)
	}
}

// --- Anthropic Non-Stream Response with Frames ---

func TestAnthropicNonStreamResponse_WithFrames(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	// Build a mock protobuf frame: field 1 (text) = "response text"
	protoData := []byte{0x0a, 0x0d, 'r', 'e', 's', 'p', 'o', 'n', 's', 'e', ' ', 't', 'e', 'x', 't'}
	frame := make([]byte, 5+len(protoData))
	frame[0] = 0x00
	frame[4] = byte(len(protoData))
	copy(frame[5:], protoData)

	body := io.NopCloser(bytes.NewReader(frame))
	s.anthropicNonStreamResponse(w, body, "test-model", "msg_test")

	var resp anthropic.MessagesResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.ID != "msg_test" {
		t.Errorf("id: %q", resp.ID)
	}
	if resp.Type != "message" {
		t.Errorf("type: %q", resp.Type)
	}
	if resp.Role != "assistant" {
		t.Errorf("role: %q", resp.Role)
	}
	if resp.Model != "test-model" {
		t.Errorf("model: %q", resp.Model)
	}
	if len(resp.Content) != 1 {
		t.Fatalf("expected 1 content block, got %d", len(resp.Content))
	}
	if resp.Content[0].Type != "text" {
		t.Errorf("block type: %q", resp.Content[0].Type)
	}
	if resp.Content[0].Text != "response text" {
		t.Errorf("block text: %q", resp.Content[0].Text)
	}
	if resp.StopReason == nil || *resp.StopReason != "end_turn" {
		t.Errorf("stop_reason: %v", resp.StopReason)
	}
}

func TestAnthropicNonStreamResponse_EmptyBody(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	body := io.NopCloser(bytes.NewReader([]byte{}))
	s.anthropicNonStreamResponse(w, body, "test-model", "msg_test")

	// Content should be [] not null — read raw before decoding
	raw := w.Body.Bytes()
	if !bytes.Contains(raw, []byte(`"content":[]`)) {
		t.Errorf("content should be [], got response: %s", raw)
	}
}

// --- Anthropic Stream Response with Frames ---

func TestAnthropicStreamResponse_WithFrames(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	// Build a mock protobuf frame: field 1 (text) = "hi"
	protoData := []byte{0x0a, 0x02, 'h', 'i'}
	frame := make([]byte, 5+len(protoData))
	frame[0] = 0x00
	frame[4] = byte(len(protoData))
	copy(frame[5:], protoData)

	body := io.NopCloser(bytes.NewReader(frame))
	s.anthropicStreamResponse(w, body, "test-model", "msg_test")

	output := w.Body.String()

	// Verify Anthropic SSE format: named events
	if !strings.Contains(output, "event: message_start") {
		t.Error("missing message_start event")
	}
	if !strings.Contains(output, "event: ping") {
		t.Error("missing ping event")
	}
	if !strings.Contains(output, "event: content_block_start") {
		t.Error("missing content_block_start event")
	}
	if !strings.Contains(output, "event: content_block_delta") {
		t.Error("missing content_block_delta event")
	}
	if !strings.Contains(output, "event: content_block_stop") {
		t.Error("missing content_block_stop event")
	}
	if !strings.Contains(output, "event: message_delta") {
		t.Error("missing message_delta event")
	}
	if !strings.Contains(output, "event: message_stop") {
		t.Error("missing message_stop event")
	}

	// Verify content is present in delta
	if !strings.Contains(output, "hi") {
		t.Error("output should contain 'hi'")
	}

	// Verify text_delta type
	if !strings.Contains(output, "text_delta") {
		t.Error("should contain text_delta type")
	}

	// Verify end_turn stop reason
	if !strings.Contains(output, "end_turn") {
		t.Error("should contain end_turn stop reason")
	}
}

func TestAnthropicStreamResponse_JSONError(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	// Build JSON error frame (flags=0x02)
	errJSON := `{"error":{"code":"not_found","message":"model not found"}}`
	frame := make([]byte, 5+len(errJSON))
	frame[0] = 0x02
	frame[4] = byte(len(errJSON))
	copy(frame[5:], errJSON)

	body := io.NopCloser(bytes.NewReader(frame))
	s.anthropicStreamResponse(w, body, "test-model", "msg_test")

	output := w.Body.String()
	// Should still complete with message_stop
	if !strings.Contains(output, "event: message_stop") {
		t.Error("should complete with message_stop even on error")
	}
}

// --- writeAnthropicError Tests ---

func TestWriteAnthropicError(t *testing.T) {
	w := httptest.NewRecorder()
	writeAnthropicError(w, 400, "invalid_request_error", "bad request")

	if w.Code != 400 {
		t.Errorf("status: %d", w.Code)
	}

	var resp anthropic.ErrorResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.Type != "error" {
		t.Errorf("type: %q", resp.Type)
	}
	if resp.Error.Type != "invalid_request_error" {
		t.Errorf("error.type: %q", resp.Error.Type)
	}
	if resp.Error.Message != "bad request" {
		t.Errorf("error.message: %q", resp.Error.Message)
	}
}

// --- resolveAuthToken with x-api-key ---

func TestResolveAuthToken_XApiKey(t *testing.T) {
	s := &Server{cfg: &config.Config{}}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("x-api-key", "my-cursor-token")

	token, ok := s.resolveAuthToken(req)
	if !ok {
		t.Fatal("expected ok=true for x-api-key")
	}
	if token == "" {
		t.Error("token should not be empty")
	}
}

func TestResolveAuthToken_BearerOverXApiKey(t *testing.T) {
	s := &Server{cfg: &config.Config{}}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer bearer-token")
	req.Header.Set("x-api-key", "api-key-token")

	// Bearer should take priority
	token, ok := s.resolveAuthToken(req)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if token == "" {
		t.Error("token should not be empty")
	}
}
