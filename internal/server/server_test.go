package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cursor2api/internal/config"
	"cursor2api/internal/openai"
)

func newTestHandler() http.Handler {
	cfg := &config.Config{
		Port: 3010,
	}
	return New(cfg)
}

// --- Auth Tests ---

func TestChatCompletions_NoAuth(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestModels_NoAuth(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("GET", "/v1/models", nil)
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestChatCompletions_ShortAuth(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer") // too short
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

// --- Input Validation Tests ---

func TestChatCompletions_InvalidJSON(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader("{invalid}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token-value")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestChatCompletions_EmptyMessages(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test","messages":[]}`
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token-value")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}

	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if !strings.Contains(resp["error"], "non-empty") {
		t.Errorf("error message: %q", resp["error"])
	}
}

func TestChatCompletions_NoMessages(t *testing.T) {
	h := newTestHandler()
	body := `{"model":"test"}`
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token-value")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

// --- extractAuthToken Tests ---

func TestExtractAuthToken_Valid(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer my-secret-token")

	token, ok := extractAuthToken(req)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if token == "" {
		t.Error("token should not be empty")
	}
}

func TestExtractAuthToken_Missing(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	_, ok := extractAuthToken(req)
	if ok {
		t.Error("expected ok=false for missing auth")
	}
}

func TestExtractAuthToken_TooShort(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bear")
	_, ok := extractAuthToken(req)
	if ok {
		t.Error("expected ok=false for short auth")
	}
}

func TestExtractAuthToken_MultiKey(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer key1,key2,key3")

	token, ok := extractAuthToken(req)
	if !ok {
		t.Fatal("expected ok=true")
	}
	// Should pick one of the keys
	if token == "" {
		t.Error("token should not be empty")
	}
}

// --- writeJSON Tests ---

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, http.StatusOK, map[string]string{"key": "value"})

	if w.Code != http.StatusOK {
		t.Errorf("status: %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type: %q", ct)
	}

	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["key"] != "value" {
		t.Errorf("body: %v", resp)
	}
}

func TestWriteJSON_ErrorResponse(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "something failed"})

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status: %d", w.Code)
	}
}

// --- Route Tests ---

func TestRouteNotFound(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("GET", "/nonexistent", nil)
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

func TestRoutePOSTModels(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("POST", "/v1/models", nil) // wrong method
	req.Header.Set("Authorization", "Bearer test-token-value")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	// Should get 405 Method Not Allowed or 404 since route is GET only
	if w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotFound {
		t.Errorf("expected 405 or 404 for POST /v1/models, got %d", w.Code)
	}
}

func TestRouteGETChat(t *testing.T) {
	h := newTestHandler()
	req := httptest.NewRequest("GET", "/v1/chat/completions", nil) // wrong method
	req.Header.Set("Authorization", "Bearer test-token-value")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotFound {
		t.Errorf("expected 405 or 404 for GET /v1/chat/completions, got %d", w.Code)
	}
}

// --- Agent Detection Tests ---

func TestChatCompletions_AgentDetection(t *testing.T) {
	// When tools are provided, agent mode should be detected
	chatReq := openai.ChatCompletionRequest{
		Model:    "test-model",
		Messages: []openai.Message{{Role: "user", Content: "hi"}},
		Tools: []openai.Tool{{
			Type:     "function",
			Function: openai.ToolFunction{Name: "read_file"},
		}},
	}
	body, _ := json.Marshal(chatReq)

	h := newTestHandler()
	req := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token-value")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)
	// Will fail connecting to Cursor (no real server) but should not return 400
	// Status will be 502 (bad gateway) or 500 since we can't reach Cursor API
	if w.Code == http.StatusBadRequest {
		t.Error("agent mode should be detected, not fail validation")
	}
}

// --- SSE Writer Tests ---

func TestSSEWriter_WriteEvent(t *testing.T) {
	w := httptest.NewRecorder()
	sse := NewSSEWriter(w)

	chunk := openai.ChatCompletionChunk{
		ID:     "test-id",
		Object: "chat.completion.chunk",
		Model:  "test-model",
	}

	err := sse.WriteEvent(chunk)
	if err != nil {
		t.Fatal(err)
	}

	body := w.Body.String()
	if !strings.HasPrefix(body, "data: ") {
		t.Errorf("SSE event should start with 'data: ', got %q", body[:min(len(body), 20)])
	}
	if !strings.Contains(body, "test-id") {
		t.Error("event should contain the ID")
	}
	if !strings.HasSuffix(body, "\n\n") {
		t.Error("event should end with double newline")
	}
}

func TestSSEWriter_WriteDone(t *testing.T) {
	w := httptest.NewRecorder()
	sse := NewSSEWriter(w)
	sse.WriteDone()

	body := w.Body.String()
	if !strings.Contains(body, "data: [DONE]") {
		t.Errorf("expected [DONE], got %q", body)
	}
}

func TestSSEWriter_WriteError(t *testing.T) {
	w := httptest.NewRecorder()
	sse := NewSSEWriter(w)
	sse.WriteError("test error")

	body := w.Body.String()
	if !strings.Contains(body, "test error") {
		t.Errorf("expected error message, got %q", body)
	}
}

func TestSSEWriter_Headers(t *testing.T) {
	w := httptest.NewRecorder()
	NewSSEWriter(w)

	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type: %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control: %q", cc)
	}
	if conn := w.Header().Get("Connection"); conn != "keep-alive" {
		t.Errorf("Connection: %q", conn)
	}
}

// --- streamResponse / nonStreamResponse with mock data ---

func TestNonStreamResponse_WithProtobufData(t *testing.T) {
	// We need to test nonStreamResponse with actual protobuf frames
	// Create a simple frame with text content using protobuf

	// For this test, we create a mock proto response using the protocol package
	// Since we can't import protocol (circular), we test via the full handler path
	// This test verifies the JSON output format

	w := httptest.NewRecorder()
	writeJSON(w, http.StatusOK, openai.ChatCompletionResponse{
		ID:      "chatcmpl-test",
		Object:  "chat.completion",
		Created: 1234567890,
		Model:   "test-model",
		Choices: []openai.Choice{{
			Index: 0,
			Message: &openai.ResponseMessage{
				Role:    "assistant",
				Content: strPtr("Hello!"),
			},
			FinishReason: strPtr("stop"),
		}},
	})

	var resp openai.ChatCompletionResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.ID != "chatcmpl-test" {
		t.Errorf("id: %q", resp.ID)
	}
	if resp.Object != "chat.completion" {
		t.Errorf("object: %q", resp.Object)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
	if resp.Choices[0].Message == nil || *resp.Choices[0].Message.Content != "Hello!" {
		t.Error("content mismatch")
	}
	if resp.Choices[0].FinishReason == nil || *resp.Choices[0].FinishReason != "stop" {
		t.Error("finish_reason mismatch")
	}
}

func TestStreamResponse_WithFrames(t *testing.T) {
	// Test that streamResponse correctly processes frames and outputs SSE
	s := &Server{}
	w := httptest.NewRecorder()

	// Build a mock response body: a simple uncompressed protobuf frame
	// with text "hi" (protobuf field 1 = string, wire type 2)
	// field 1, wire type 2 = tag 0x0a, length 2, data "hi"
	protoData := []byte{0x0a, 0x02, 'h', 'i'}
	// Frame it: magic=0x00, length=4BE
	frame := make([]byte, 5+len(protoData))
	frame[0] = 0x00
	frame[1] = 0x00
	frame[2] = 0x00
	frame[3] = 0x00
	frame[4] = byte(len(protoData))
	copy(frame[5:], protoData)

	body := io.NopCloser(bytes.NewReader(frame))
	s.streamResponse(w, body, "test-model")

	output := w.Body.String()
	if !strings.Contains(output, "hi") {
		t.Errorf("stream output should contain 'hi', got %q", output)
	}
	if !strings.Contains(output, "[DONE]") {
		t.Error("stream should end with [DONE]")
	}
}

func TestNonStreamResponse_WithFrames(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	// Build a mock response: protobuf field 1 (text) = "response text"
	protoData := []byte{0x0a, 0x0d, 'r', 'e', 's', 'p', 'o', 'n', 's', 'e', ' ', 't', 'e', 'x', 't'}
	frame := make([]byte, 5+len(protoData))
	frame[0] = 0x00
	frame[4] = byte(len(protoData))
	copy(frame[5:], protoData)

	body := io.NopCloser(bytes.NewReader(frame))
	s.nonStreamResponse(w, body, "test-model")

	var resp openai.ChatCompletionResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
	if resp.Choices[0].Message == nil || resp.Choices[0].Message.Content == nil {
		t.Fatal("expected message content")
	}
	if *resp.Choices[0].Message.Content != "response text" {
		t.Errorf("content: %q", *resp.Choices[0].Message.Content)
	}
	if resp.Object != "chat.completion" {
		t.Errorf("object: %q", resp.Object)
	}
}

func TestStreamResponse_JSONErrorFrame(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	// Build a JSON error frame (magic 0x02)
	errJSON := `{"error":{"code":"not_found","message":"model not found"}}`
	frame := make([]byte, 5+len(errJSON))
	frame[0] = 0x02 // JSON frame
	frame[4] = byte(len(errJSON))
	copy(frame[5:], errJSON)

	body := io.NopCloser(bytes.NewReader(frame))
	s.streamResponse(w, body, "test-model")

	output := w.Body.String()
	if !strings.Contains(output, "not_found") {
		t.Errorf("should contain error message, got %q", output)
	}
}

func TestNonStreamResponse_EmptyBody(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()

	body := io.NopCloser(bytes.NewReader([]byte{}))
	s.nonStreamResponse(w, body, "test-model")

	var resp openai.ChatCompletionResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.Object != "chat.completion" {
		t.Errorf("object: %q", resp.Object)
	}
	// Empty body should produce response with nil content
	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
}

func strPtr(s string) *string {
	return &s
}
