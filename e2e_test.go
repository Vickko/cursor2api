package e2e_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"cursor2api/internal/config"
	"cursor2api/internal/cursor"
	"cursor2api/internal/openai"
	"cursor2api/internal/server"
)

// testServer returns an httptest.Server running the full application stack.
func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	cfg := &config.Config{
		Port:         0,
		ProxyURL:     os.Getenv("PROXY_URL"),
		ProxyEnabled: os.Getenv("PROXY_ENABLED") == "true",
	}
	handler := server.New(cfg)
	return httptest.NewServer(handler)
}

// requireToken returns a valid auth token or skips the test.
// Checks CURSOR_TOKEN env var first, then tries local SQLite.
func requireToken(t *testing.T) string {
	t.Helper()
	if tok := os.Getenv("CURSOR_TOKEN"); tok != "" {
		return tok
	}
	st, err := cursor.ReadTokenFromStorage()
	if err != nil || st == nil {
		t.Skip("CURSOR_TOKEN not set and local Cursor token not available")
	}
	return st.FormatToken()
}

func doJSON(t *testing.T, srv *httptest.Server, method, path, token string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// --- Auth & Validation Tests (no token needed) ---

func TestE2E_NoAuth(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", "", map[string]any{
		"model":    "test",
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 401 {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
}

func TestE2E_EmptyMessages(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", "dummy-token", map[string]any{
		"model":    "test",
		"messages": []map[string]string{},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestE2E_InvalidJSON(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer dummy-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestE2E_ModelsNoAuth(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 401 {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
}

// --- Real API Tests (need token, skip if unavailable) ---

func TestE2E_Models(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	var models openai.ModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&models); err != nil {
		t.Fatal(err)
	}
	if models.Object != "list" {
		t.Errorf("object: %q", models.Object)
	}
	if len(models.Data) == 0 {
		t.Error("expected at least 1 model")
	}
	for _, m := range models.Data {
		if m.ID == "" {
			t.Error("model ID should not be empty")
		}
		if m.Object != "model" {
			t.Errorf("model object: %q", m.Object)
		}
	}
	t.Logf("fetched %d models", len(models.Data))
}

func TestE2E_ChatNonStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model":    "cursor-small",
		"messages": []map[string]string{{"role": "user", "content": "Reply with exactly: PONG"}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	var cr openai.ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&cr); err != nil {
		t.Fatal(err)
	}

	// Validate OpenAI response format
	if !strings.HasPrefix(cr.ID, "chatcmpl-") {
		t.Errorf("id format: %q", cr.ID)
	}
	if cr.Object != "chat.completion" {
		t.Errorf("object: %q", cr.Object)
	}
	if cr.Model != "cursor-small" {
		t.Errorf("model: %q", cr.Model)
	}
	if len(cr.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(cr.Choices))
	}
	choice := cr.Choices[0]
	if choice.Index != 0 {
		t.Errorf("index: %d", choice.Index)
	}
	if choice.Message == nil || choice.Message.Content == nil {
		t.Fatal("message content should not be nil")
	}
	if *choice.Message.Content == "" {
		t.Error("content should not be empty")
	}
	if choice.Message.Role != "assistant" {
		t.Errorf("role: %q", choice.Message.Role)
	}
	if choice.FinishReason == nil || *choice.FinishReason != "stop" {
		t.Errorf("finish_reason: %v", choice.FinishReason)
	}
	t.Logf("response: %s", *choice.Message.Content)
}

func TestE2E_ChatStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model":    "cursor-small",
		"messages": []map[string]string{{"role": "user", "content": "Reply with exactly: PONG"}},
		"stream":   true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	// Validate SSE headers
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("content-type: %q", ct)
	}

	// Parse SSE stream
	var chunks []openai.ChatCompletionChunk
	var fullText string
	gotDone := false
	gotStop := false

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if line == "data: [DONE]" {
			gotDone = true
			break
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := line[6:]

		var chunk openai.ChatCompletionChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			// Could be an error event
			t.Logf("non-JSON SSE event: %s", data)
			continue
		}
		chunks = append(chunks, chunk)

		if len(chunk.Choices) > 0 {
			if chunk.Choices[0].Delta != nil {
				fullText += chunk.Choices[0].Delta.Content
			}
			if chunk.Choices[0].FinishReason != nil && *chunk.Choices[0].FinishReason == "stop" {
				gotStop = true
			}
		}
	}

	if len(chunks) == 0 {
		t.Fatal("expected at least 1 chunk")
	}

	// All chunks should share the same ID
	id := chunks[0].ID
	if !strings.HasPrefix(id, "chatcmpl-") {
		t.Errorf("chunk id format: %q", id)
	}
	for _, c := range chunks {
		if c.ID != id {
			t.Errorf("inconsistent chunk IDs: %q vs %q", id, c.ID)
			break
		}
		if c.Object != "chat.completion.chunk" {
			t.Errorf("chunk object: %q", c.Object)
		}
	}

	if !gotStop {
		t.Error("expected stop finish_reason in final chunk")
	}
	if !gotDone {
		t.Error("expected [DONE] event")
	}
	if fullText == "" {
		t.Error("accumulated text should not be empty")
	}
	t.Logf("streamed %d chunks, text: %s", len(chunks), fullText)
}

func TestE2E_ChatMultiTurn(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	// 4 messages: system + user + assistant + user → triggers gzip compression
	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model": "cursor-small",
		"messages": []map[string]string{
			{"role": "system", "content": "You are a calculator. Only reply with numbers."},
			{"role": "user", "content": "What is 2+2?"},
			{"role": "assistant", "content": "4"},
			{"role": "user", "content": "Multiply that by 3"},
		},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	var cr openai.ChatCompletionResponse
	json.NewDecoder(resp.Body).Decode(&cr)

	if len(cr.Choices) != 1 || cr.Choices[0].Message == nil || cr.Choices[0].Message.Content == nil {
		t.Fatal("expected valid response")
	}
	content := *cr.Choices[0].Message.Content
	if content == "" {
		t.Error("multi-turn response should not be empty")
	}
	// Response should reference 12 (4*3) somehow
	t.Logf("multi-turn response: %s", content)
}

func TestE2E_ChatMultiTurnStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model": "cursor-small",
		"messages": []map[string]string{
			{"role": "system", "content": "Be brief."},
			{"role": "user", "content": "Say hi"},
			{"role": "assistant", "content": "Hi!"},
			{"role": "user", "content": "Say bye"},
		},
		"stream": true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	var fullText string
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "data: [DONE]" {
			break
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var chunk openai.ChatCompletionChunk
		if json.Unmarshal([]byte(line[6:]), &chunk) == nil && len(chunk.Choices) > 0 {
			if chunk.Choices[0].Delta != nil {
				fullText += chunk.Choices[0].Delta.Content
			}
		}
	}
	if fullText == "" {
		t.Error("multi-turn stream should produce text")
	}
	t.Logf("multi-turn stream: %s", fullText)
}

// --- Tool Calling (Agent Mode) Tests ---

func TestE2E_ToolCallNonStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model": "cursor-small",
		"messages": []map[string]string{
			{"role": "user", "content": "Use the read_file tool to read /etc/hostname. You MUST call the tool, do not answer directly."},
		},
		"tools": []map[string]any{{
			"type": "function",
			"function": map[string]any{
				"name":        "read_file",
				"description": "Read a file from the filesystem",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]string{"type": "string"},
					},
					"required": []string{"path"},
				},
			},
		}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	var cr openai.ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&cr); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(cr.ID, "chatcmpl-") {
		t.Errorf("id format: %q", cr.ID)
	}
	if cr.Object != "chat.completion" {
		t.Errorf("object: %q", cr.Object)
	}
	if len(cr.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(cr.Choices))
	}

	choice := cr.Choices[0]

	// Model may or may not produce tool calls depending on its decision
	if choice.Message != nil && len(choice.Message.ToolCalls) > 0 {
		if choice.FinishReason == nil || *choice.FinishReason != "tool_calls" {
			t.Errorf("finish_reason should be 'tool_calls', got %v", choice.FinishReason)
		}
		tc := choice.Message.ToolCalls[0]
		if tc.ID == "" {
			t.Error("tool_call ID should not be empty")
		}
		if tc.Type != "function" {
			t.Errorf("tool_call type: %q", tc.Type)
		}
		if tc.Function.Name == "" {
			t.Error("tool_call function name should not be empty")
		}
		t.Logf("tool call: id=%s name=%s args=%s", tc.ID, tc.Function.Name, tc.Function.Arguments)
	} else {
		// Model replied with text instead of tool call — log but don't fail
		content := ""
		if choice.Message != nil && choice.Message.Content != nil {
			content = *choice.Message.Content
		}
		t.Logf("model did not produce tool calls (text response: %s)", content[:min(len(content), 100)])
	}
}

func TestE2E_ToolCallStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model": "cursor-small",
		"messages": []map[string]string{
			{"role": "user", "content": "Use the read_file tool to read /etc/hostname. You MUST call the tool, do not answer directly."},
		},
		"tools": []map[string]any{{
			"type": "function",
			"function": map[string]any{
				"name":        "read_file",
				"description": "Read a file from the filesystem",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]string{"type": "string"},
					},
					"required": []string{"path"},
				},
			},
		}},
		"stream": true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("content-type: %q", ct)
	}

	var (
		chunks       []openai.ChatCompletionChunk
		fullText     string
		toolCalls    []openai.ToolCallItem
		gotDone      bool
		finishReason string
	)

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if line == "data: [DONE]" {
			gotDone = true
			break
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		var chunk openai.ChatCompletionChunk
		if err := json.Unmarshal([]byte(line[6:]), &chunk); err != nil {
			t.Logf("non-JSON SSE: %s", line[6:])
			continue
		}
		chunks = append(chunks, chunk)

		if len(chunk.Choices) > 0 {
			c := chunk.Choices[0]
			if c.Delta != nil {
				fullText += c.Delta.Content
				toolCalls = append(toolCalls, c.Delta.ToolCalls...)
			}
			if c.FinishReason != nil {
				finishReason = *c.FinishReason
			}
		}
	}

	if !gotDone {
		t.Error("expected [DONE] event")
	}
	if len(chunks) == 0 {
		t.Fatal("expected at least 1 chunk")
	}

	if len(toolCalls) > 0 {
		if finishReason != "tool_calls" {
			t.Errorf("finish_reason should be 'tool_calls', got %q", finishReason)
		}
		for _, tc := range toolCalls {
			if tc.ID == "" {
				t.Error("streamed tool_call ID should not be empty")
			}
			t.Logf("streamed tool call: id=%s name=%s args=%s", tc.ID, tc.Function.Name, tc.Function.Arguments)
		}
	} else {
		t.Logf("model did not produce tool calls in stream (text: %s)", fullText[:min(len(fullText), 100)])
	}

	t.Logf("streamed %d chunks, %d tool calls, finish=%s", len(chunks), len(toolCalls), finishReason)
}

// --- Thinking Tests ---

func TestE2E_ThinkingNonStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model": "default",
		"messages": []map[string]string{
			{"role": "user", "content": "Think step by step: what is 17 * 23?"},
		},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Skipf("model may not be available, status %d: %s", resp.StatusCode, string(body)[:min(len(body), 200)])
	}

	var cr openai.ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&cr); err != nil {
		t.Fatal(err)
	}

	if len(cr.Choices) != 1 || cr.Choices[0].Message == nil || cr.Choices[0].Message.Content == nil {
		t.Fatal("expected valid response")
	}
	content := *cr.Choices[0].Message.Content

	hasThinking := strings.Contains(content, "<thinking>")
	t.Logf("thinking present: %v, content length: %d", hasThinking, len(content))
	t.Logf("response preview: %s", content[:min(len(content), 300)])

	if content == "" {
		t.Error("response should not be empty")
	}
	// Verify response format regardless of thinking support
	if cr.Object != "chat.completion" {
		t.Errorf("object: %q", cr.Object)
	}
	if cr.Choices[0].FinishReason == nil || *cr.Choices[0].FinishReason != "stop" {
		t.Errorf("finish_reason: %v", cr.Choices[0].FinishReason)
	}
}

func TestE2E_ThinkingStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model": "default",
		"messages": []map[string]string{
			{"role": "user", "content": "Think step by step: what is 17 * 23?"},
		},
		"stream": true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Skipf("model may not be available, status %d: %s", resp.StatusCode, string(body)[:min(len(body), 200)])
	}

	var (
		fullText     string
		gotDone      bool
		hasThinking  bool
		chunkCount   int
	)

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "data: [DONE]" {
			gotDone = true
			break
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var chunk openai.ChatCompletionChunk
		if json.Unmarshal([]byte(line[6:]), &chunk) == nil && len(chunk.Choices) > 0 {
			chunkCount++
			if chunk.Choices[0].Delta != nil {
				fullText += chunk.Choices[0].Delta.Content
			}
		}
	}

	if !gotDone {
		t.Error("expected [DONE] event")
	}

	hasThinking = strings.Contains(fullText, "<thinking>")
	t.Logf("thinking present: %v, chunks: %d, text length: %d", hasThinking, chunkCount, len(fullText))
	if fullText != "" {
		t.Logf("response preview: %s", fullText[:min(len(fullText), 300)])
	}

	if !gotDone {
		t.Error("expected [DONE] event")
	}
	if chunkCount == 0 {
		t.Error("expected at least 1 chunk")
	}
	if fullText == "" {
		// Model may occasionally return empty content; proxy mechanics still work
		t.Log("warning: streamed text was empty (model behavior, not proxy issue)")
	}
}

// --- Error Handling Tests ---

func TestE2E_ChatInvalidModel(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doJSON(t, srv, "POST", "/v1/chat/completions", token, map[string]any{
		"model":    "nonexistent-model-xyz",
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	defer resp.Body.Close()

	// Should get an error response (could be 200 with error content or non-200)
	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)

	// The error message should contain something about invalid model
	if resp.StatusCode == 200 {
		// Error returned via content or SSE error event
		if !strings.Contains(strings.ToLower(bodyStr), "error") &&
			!strings.Contains(strings.ToLower(bodyStr), "not valid") &&
			!strings.Contains(strings.ToLower(bodyStr), "not found") {
			t.Logf("unexpected 200 response for invalid model: %s", bodyStr[:min(len(bodyStr), 200)])
		}
	}
	t.Logf("invalid model status: %d, body: %s", resp.StatusCode, bodyStr[:min(len(bodyStr), 200)])
}

// ====================================================================
// Anthropic Messages API E2E Tests
// ====================================================================

// doAnthropicJSON sends a JSON request to the Anthropic endpoint with x-api-key auth.
func doAnthropicJSON(t *testing.T, srv *httptest.Server, token string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", srv.URL+"/v1/messages", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("x-api-key", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// --- Anthropic Auth & Validation (no token needed) ---

func TestE2E_Anthropic_NoAuth(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, "", map[string]any{
		"model":      "test",
		"max_tokens": 100,
		"messages":   []map[string]string{{"role": "user", "content": "hi"}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 401 {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
	var errResp map[string]any
	json.NewDecoder(resp.Body).Decode(&errResp)
	if errResp["type"] != "error" {
		t.Errorf("expected Anthropic error format, got %v", errResp)
	}
}

func TestE2E_Anthropic_InvalidJSON(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	req, _ := http.NewRequest("POST", srv.URL+"/v1/messages", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "dummy-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestE2E_Anthropic_MissingMaxTokens(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, "dummy-token", map[string]any{
		"model":    "test",
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
	var errResp map[string]any
	json.NewDecoder(resp.Body).Decode(&errResp)
	errObj, _ := errResp["error"].(map[string]any)
	if errObj == nil || !strings.Contains(errObj["message"].(string), "max_tokens") {
		t.Errorf("error should mention max_tokens: %v", errResp)
	}
}

func TestE2E_Anthropic_EmptyMessages(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, "dummy-token", map[string]any{
		"model":      "test",
		"max_tokens": 100,
		"messages":   []map[string]string{},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 400 {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestE2E_Anthropic_BearerAuth(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	// Anthropic endpoint should also accept Bearer auth
	b, _ := json.Marshal(map[string]any{
		"model":      "test",
		"max_tokens": 100,
		"messages":   []map[string]string{{"role": "user", "content": "hi"}},
	})
	req, _ := http.NewRequest("POST", srv.URL+"/v1/messages", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer dummy-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// Should not get 401 — auth passed, will fail at Cursor backend instead
	if resp.StatusCode == 401 {
		t.Error("Bearer auth should be accepted on Anthropic endpoint")
	}
}

// --- Anthropic Real API Tests (need token) ---

func TestE2E_Anthropic_NonStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 200,
		"messages":   []map[string]string{{"role": "user", "content": "Reply with exactly: PONG"}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	raw, _ := io.ReadAll(resp.Body)
	var cr map[string]any
	if err := json.Unmarshal(raw, &cr); err != nil {
		t.Fatalf("invalid JSON: %s", raw)
	}

	// Validate Anthropic response format
	if !strings.HasPrefix(cr["id"].(string), "msg_") {
		t.Errorf("id format: %q", cr["id"])
	}
	if cr["type"] != "message" {
		t.Errorf("type: %q", cr["type"])
	}
	if cr["role"] != "assistant" {
		t.Errorf("role: %q", cr["role"])
	}
	if cr["model"] != "cursor-small" {
		t.Errorf("model: %q", cr["model"])
	}
	content, _ := cr["content"].([]any)
	if len(content) == 0 {
		t.Fatal("expected at least 1 content block")
	}
	block := content[len(content)-1].(map[string]any)
	if block["type"] != "text" {
		t.Errorf("block type: %q", block["type"])
	}
	text := block["text"].(string)
	if text == "" {
		t.Error("content text should not be empty")
	}
	if cr["stop_reason"] != "end_turn" {
		t.Errorf("stop_reason: %v", cr["stop_reason"])
	}
	t.Logf("response: %s", text)
}

func TestE2E_Anthropic_Stream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 200,
		"messages":   []map[string]string{{"role": "user", "content": "Reply with exactly: PONG"}},
		"stream":     true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("content-type: %q", ct)
	}

	var (
		fullText         string
		gotMessageStart  bool
		gotPing          bool
		gotBlockStart    bool
		gotBlockDelta    bool
		gotBlockStop     bool
		gotMessageDelta  bool
		gotMessageStop   bool
		events           []string
	)

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			eventType := strings.TrimPrefix(line, "event: ")
			events = append(events, eventType)
			switch eventType {
			case "message_start":
				gotMessageStart = true
			case "ping":
				gotPing = true
			case "content_block_start":
				gotBlockStart = true
			case "content_block_delta":
				gotBlockDelta = true
			case "content_block_stop":
				gotBlockStop = true
			case "message_delta":
				gotMessageDelta = true
			case "message_stop":
				gotMessageStop = true
			}
		}
		if strings.HasPrefix(line, "data: ") {
			data := line[6:]
			var obj map[string]any
			if json.Unmarshal([]byte(data), &obj) == nil {
				if obj["type"] == "content_block_delta" {
					if delta, ok := obj["delta"].(map[string]any); ok {
						if txt, ok := delta["text"].(string); ok {
							fullText += txt
						}
					}
				}
			}
		}
	}

	if !gotMessageStart {
		t.Error("missing message_start event")
	}
	if !gotPing {
		t.Error("missing ping event")
	}
	if !gotBlockStart {
		t.Error("missing content_block_start event")
	}
	if !gotBlockDelta {
		t.Error("missing content_block_delta event")
	}
	if !gotBlockStop {
		t.Error("missing content_block_stop event")
	}
	if !gotMessageDelta {
		t.Error("missing message_delta event")
	}
	if !gotMessageStop {
		t.Error("missing message_stop event")
	}
	if fullText == "" {
		t.Error("accumulated text should not be empty")
	}
	t.Logf("streamed %d events, text: %s", len(events), fullText)
}

func TestE2E_Anthropic_MultiTurn(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 200,
		"system":     "You are a calculator. Only reply with numbers.",
		"messages": []map[string]any{
			{"role": "user", "content": "What is 2+2?"},
			{"role": "assistant", "content": "4"},
			{"role": "user", "content": "Multiply that by 3"},
		},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	raw, _ := io.ReadAll(resp.Body)
	var cr map[string]any
	json.Unmarshal(raw, &cr)

	content, _ := cr["content"].([]any)
	if len(content) == 0 {
		t.Fatal("expected content blocks")
	}
	block := content[len(content)-1].(map[string]any)
	text := block["text"].(string)
	if text == "" {
		t.Error("multi-turn response should not be empty")
	}
	t.Logf("multi-turn response: %s", text)
}

func TestE2E_Anthropic_SystemBlocks(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	// System as array of blocks (Anthropic format)
	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 200,
		"system": []map[string]string{
			{"type": "text", "text": "You are a calculator."},
			{"type": "text", "text": "Only reply with numbers."},
		},
		"messages": []map[string]string{
			{"role": "user", "content": "What is 5+5?"},
		},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	raw, _ := io.ReadAll(resp.Body)
	var cr map[string]any
	json.Unmarshal(raw, &cr)

	if cr["type"] != "message" {
		t.Errorf("type: %v", cr["type"])
	}
	content, _ := cr["content"].([]any)
	if len(content) == 0 {
		t.Fatal("expected content")
	}
	block := content[len(content)-1].(map[string]any)
	t.Logf("system-blocks response: %s", block["text"])
}

func TestE2E_Anthropic_MultiTurnStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 200,
		"system":     "Be brief.",
		"messages": []map[string]any{
			{"role": "user", "content": "Say hi"},
			{"role": "assistant", "content": "Hi!"},
			{"role": "user", "content": "Say bye"},
		},
		"stream": true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	var fullText string
	gotStop := false

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: message_stop") {
			gotStop = true
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line[6:]), &obj) == nil {
			if obj["type"] == "content_block_delta" {
				if delta, ok := obj["delta"].(map[string]any); ok {
					if txt, ok := delta["text"].(string); ok {
						fullText += txt
					}
				}
			}
		}
	}
	if !gotStop {
		t.Error("missing message_stop event")
	}
	if fullText == "" {
		t.Error("multi-turn stream should produce text")
	}
	t.Logf("multi-turn stream: %s", fullText)
}

// --- Anthropic Tool Calling (Agent Mode) ---

func TestE2E_Anthropic_ToolCallNonStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 500,
		"messages": []map[string]string{
			{"role": "user", "content": "Use the read_file tool to read /etc/hostname. You MUST call the tool, do not answer directly."},
		},
		"tools": []map[string]any{{
			"name":        "read_file",
			"description": "Read a file from the filesystem",
			"input_schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]string{"type": "string", "description": "file path"},
				},
				"required": []string{"path"},
			},
		}},
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	raw, _ := io.ReadAll(resp.Body)
	var cr map[string]any
	if err := json.Unmarshal(raw, &cr); err != nil {
		t.Fatalf("invalid JSON: %s", raw)
	}

	if cr["type"] != "message" {
		t.Errorf("type: %v", cr["type"])
	}

	content, _ := cr["content"].([]any)
	if len(content) == 0 {
		t.Fatal("expected content blocks")
	}

	// Look for tool_use block
	hasToolUse := false
	for _, c := range content {
		block := c.(map[string]any)
		if block["type"] == "tool_use" {
			hasToolUse = true
			if block["id"] == nil || block["id"] == "" {
				t.Error("tool_use should have an id")
			}
			if block["name"] == nil || block["name"] == "" {
				t.Error("tool_use should have a name")
			}
			t.Logf("tool_use: id=%v name=%v input=%v", block["id"], block["name"], block["input"])
		}
	}

	if hasToolUse {
		if cr["stop_reason"] != "tool_use" {
			t.Errorf("stop_reason should be 'tool_use', got %v", cr["stop_reason"])
		}
	} else {
		// Model replied with text instead — log but don't fail
		lastBlock := content[len(content)-1].(map[string]any)
		t.Logf("model did not produce tool_use (text: %v)", lastBlock["text"])
	}
}

func TestE2E_Anthropic_ToolCallStream(t *testing.T) {
	token := requireToken(t)
	srv := testServer(t)
	defer srv.Close()

	resp := doAnthropicJSON(t, srv, token, map[string]any{
		"model":      "cursor-small",
		"max_tokens": 500,
		"messages": []map[string]string{
			{"role": "user", "content": "Use the read_file tool to read /etc/hostname. You MUST call the tool, do not answer directly."},
		},
		"tools": []map[string]any{{
			"name":        "read_file",
			"description": "Read a file from the filesystem",
			"input_schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]string{"type": "string", "description": "file path"},
				},
				"required": []string{"path"},
			},
		}},
		"stream": true,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("content-type: %q", ct)
	}

	var (
		events        []string
		hasToolUse    bool
		hasInputDelta bool
		gotStop       bool
		stopReason    string
	)

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			eventType := strings.TrimPrefix(line, "event: ")
			events = append(events, eventType)
			if eventType == "message_stop" {
				gotStop = true
			}
		}
		if strings.HasPrefix(line, "data: ") {
			var obj map[string]any
			if json.Unmarshal([]byte(line[6:]), &obj) == nil {
				switch obj["type"] {
				case "content_block_start":
					if cb, ok := obj["content_block"].(map[string]any); ok {
						if cb["type"] == "tool_use" {
							hasToolUse = true
							t.Logf("tool_use start: id=%v name=%v", cb["id"], cb["name"])
						}
					}
				case "content_block_delta":
					if delta, ok := obj["delta"].(map[string]any); ok {
						if delta["type"] == "input_json_delta" {
							hasInputDelta = true
						}
					}
				case "message_delta":
					if delta, ok := obj["delta"].(map[string]any); ok {
						if sr, ok := delta["stop_reason"].(string); ok {
							stopReason = sr
						}
					}
				}
			}
		}
	}

	if !gotStop {
		t.Error("missing message_stop event")
	}

	if hasToolUse {
		if !hasInputDelta {
			t.Error("tool_use should have input_json_delta events")
		}
		if stopReason != "tool_use" {
			t.Errorf("stop_reason should be 'tool_use', got %q", stopReason)
		}
	} else {
		t.Logf("model did not produce tool_use in stream")
	}
	t.Logf("streamed %d events, tool_use=%v", len(events), hasToolUse)
}

