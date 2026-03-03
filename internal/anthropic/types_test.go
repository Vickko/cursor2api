package anthropic

import (
	"encoding/json"
	"testing"
)

// --- MessageContent UnmarshalJSON ---

func TestMessageContent_String(t *testing.T) {
	var mc MessageContent
	if err := json.Unmarshal([]byte(`"hello world"`), &mc); err != nil {
		t.Fatal(err)
	}
	if !mc.IsString() {
		t.Error("expected IsString=true")
	}
	if mc.Text != "hello world" {
		t.Errorf("text: %q", mc.Text)
	}
	if mc.GetText() != "hello world" {
		t.Errorf("GetText: %q", mc.GetText())
	}
}

func TestMessageContent_Blocks(t *testing.T) {
	raw := `[{"type":"text","text":"part1"},{"type":"text","text":"part2"}]`
	var mc MessageContent
	if err := json.Unmarshal([]byte(raw), &mc); err != nil {
		t.Fatal(err)
	}
	if mc.IsString() {
		t.Error("expected IsString=false")
	}
	if len(mc.Blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(mc.Blocks))
	}
	if mc.GetText() != "part1part2" {
		t.Errorf("GetText: %q", mc.GetText())
	}
}

func TestMessageContent_ToolResult(t *testing.T) {
	raw := `[{"type":"tool_result","tool_use_id":"toolu_123","content":"file contents here"}]`
	var mc MessageContent
	if err := json.Unmarshal([]byte(raw), &mc); err != nil {
		t.Fatal(err)
	}
	if mc.GetText() != "file contents here" {
		t.Errorf("GetText: %q", mc.GetText())
	}
}

func TestMessageContent_ToolUse(t *testing.T) {
	raw := `[{"type":"tool_use","id":"toolu_abc","name":"read_file","input":{"path":"/etc/hosts"}}]`
	var mc MessageContent
	if err := json.Unmarshal([]byte(raw), &mc); err != nil {
		t.Fatal(err)
	}
	text := mc.GetText()
	if text == "" {
		t.Error("GetText should include tool_use representation")
	}
	if !containsAll(text, "read_file", "toolu_abc") {
		t.Errorf("GetText should contain tool name and id, got %q", text)
	}
}

func TestMessageContent_Mixed(t *testing.T) {
	raw := `[{"type":"text","text":"check this: "},{"type":"tool_result","tool_use_id":"id1","content":"OK"}]`
	var mc MessageContent
	if err := json.Unmarshal([]byte(raw), &mc); err != nil {
		t.Fatal(err)
	}
	if mc.GetText() != "check this: OK" {
		t.Errorf("GetText: %q", mc.GetText())
	}
}

func TestMessageContent_InvalidJSON(t *testing.T) {
	var mc MessageContent
	if err := json.Unmarshal([]byte(`123`), &mc); err == nil {
		t.Error("expected error for number input")
	}
}

func TestMessageContent_MarshalString(t *testing.T) {
	mc := MessageContent{Text: "hello"}
	b, err := json.Marshal(mc)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `"hello"` {
		t.Errorf("marshal: %s", b)
	}
}

func TestMessageContent_MarshalBlocks(t *testing.T) {
	mc := MessageContent{Blocks: []ContentBlock{{Type: "text", Text: "hi"}}}
	b, err := json.Marshal(mc)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) == `"hi"` {
		t.Error("should marshal as array, not string")
	}
}

// --- ParseSystemPrompt ---

func TestParseSystemPrompt_String(t *testing.T) {
	raw := json.RawMessage(`"You are helpful"`)
	if s := ParseSystemPrompt(raw); s != "You are helpful" {
		t.Errorf("got %q", s)
	}
}

func TestParseSystemPrompt_Blocks(t *testing.T) {
	raw := json.RawMessage(`[{"type":"text","text":"Rule 1"},{"type":"text","text":"Rule 2"}]`)
	if s := ParseSystemPrompt(raw); s != "Rule 1\nRule 2" {
		t.Errorf("got %q", s)
	}
}

func TestParseSystemPrompt_Empty(t *testing.T) {
	if s := ParseSystemPrompt(nil); s != "" {
		t.Errorf("got %q", s)
	}
	if s := ParseSystemPrompt(json.RawMessage("")); s != "" {
		t.Errorf("got %q", s)
	}
}

func TestParseSystemPrompt_SingleBlock(t *testing.T) {
	raw := json.RawMessage(`[{"type":"text","text":"Only rule"}]`)
	if s := ParseSystemPrompt(raw); s != "Only rule" {
		t.Errorf("got %q", s)
	}
}

// --- Full Message unmarshaling ---

func TestMessage_StringContent(t *testing.T) {
	raw := `{"role":"user","content":"hello"}`
	var msg Message
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Role != "user" {
		t.Errorf("role: %q", msg.Role)
	}
	if msg.Content.Text != "hello" {
		t.Errorf("content: %q", msg.Content.Text)
	}
}

func TestMessage_BlockContent(t *testing.T) {
	raw := `{"role":"user","content":[{"type":"text","text":"hi"}]}`
	var msg Message
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Role != "user" {
		t.Errorf("role: %q", msg.Role)
	}
	if len(msg.Content.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(msg.Content.Blocks))
	}
}

// --- MessagesRequest unmarshaling ---

func TestMessagesRequest_Full(t *testing.T) {
	raw := `{
		"model": "claude-3.5-sonnet",
		"max_tokens": 1024,
		"system": "Be helpful",
		"messages": [{"role": "user", "content": "hi"}],
		"stream": true,
		"tools": [{"name": "read_file", "input_schema": {"type": "object"}}]
	}`
	var req MessagesRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	if req.Model != "claude-3.5-sonnet" {
		t.Errorf("model: %q", req.Model)
	}
	if req.MaxTokens != 1024 {
		t.Errorf("max_tokens: %d", req.MaxTokens)
	}
	if !req.Stream {
		t.Error("stream should be true")
	}
	if len(req.Tools) != 1 {
		t.Errorf("tools: %d", len(req.Tools))
	}
	if req.Tools[0].Name != "read_file" {
		t.Errorf("tool name: %q", req.Tools[0].Name)
	}
}

// --- Response serialization ---

func TestMessagesResponse_ContentNotNull(t *testing.T) {
	resp := MessagesResponse{
		ID:      "msg_test",
		Type:    "message",
		Role:    "assistant",
		Content: make([]ResponseBlock, 0),
		Model:   "test",
		Usage:   Usage{},
	}
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	// content must be [] not null
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	if string(m["content"]) != "[]" {
		t.Errorf("content should be [], got %s", m["content"])
	}
}

func TestMessagesResponse_ContentNull(t *testing.T) {
	// Verify that nil slice produces null (the bug we fixed)
	resp := MessagesResponse{
		ID:    "msg_test",
		Type:  "message",
		Role:  "assistant",
		Model: "test",
		Usage: Usage{},
	}
	b, _ := json.Marshal(resp)
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	// This demonstrates why we use make([]..., 0) in the handler
	if string(m["content"]) != "null" {
		t.Errorf("nil slice should produce null, got %s", m["content"])
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		found := false
		for i := 0; i <= len(s)-len(sub); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
