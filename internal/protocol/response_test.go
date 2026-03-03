package protocol

import (
	"testing"

	pb "cursor2api/gen/cursorpb"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestParseResponse_TextOnly(t *testing.T) {
	resp := &pb.StreamUnifiedChatWithToolsResponse{
		Text: "Hello world",
	}
	data, _ := proto.Marshal(resp)

	parsed := ParseResponse(data)
	if parsed.Text != "Hello world" {
		t.Errorf("expected 'Hello world', got %q", parsed.Text)
	}
	if parsed.Thinking != "" {
		t.Errorf("expected empty thinking, got %q", parsed.Thinking)
	}
	if len(parsed.ToolCalls) != 0 {
		t.Errorf("expected no tool calls, got %d", len(parsed.ToolCalls))
	}
}

func TestParseResponse_Thinking(t *testing.T) {
	resp := &pb.StreamUnifiedChatWithToolsResponse{
		Thinking: &pb.StreamUnifiedChatWithToolsResponse_Thinking{
			Content: "Let me think about this...",
		},
	}
	data, _ := proto.Marshal(resp)

	parsed := ParseResponse(data)
	if parsed.Thinking != "Let me think about this..." {
		t.Errorf("expected thinking content, got %q", parsed.Thinking)
	}
}

func TestParseResponse_ThinkingAndText(t *testing.T) {
	resp := &pb.StreamUnifiedChatWithToolsResponse{
		Text: "The answer is 42",
		Thinking: &pb.StreamUnifiedChatWithToolsResponse_Thinking{
			Content: "Thinking...",
		},
	}
	data, _ := proto.Marshal(resp)

	parsed := ParseResponse(data)
	if parsed.Text != "The answer is 42" {
		t.Errorf("text mismatch: %q", parsed.Text)
	}
	if parsed.Thinking != "Thinking..." {
		t.Errorf("thinking mismatch: %q", parsed.Thinking)
	}
}

func TestParseResponse_ToolCallV2(t *testing.T) {
	resp := &pb.StreamUnifiedChatWithToolsResponse{
		ToolCallV2: &pb.StreamUnifiedChatWithToolsResponse_ToolCallV2{
			Tool:       pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE,
			ToolCallId: "tc-123",
			Name:       "read_file",
			RawArgs:    `{"path":"/tmp/test.txt"}`,
		},
	}
	data, _ := proto.Marshal(resp)

	parsed := ParseResponse(data)
	if len(parsed.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(parsed.ToolCalls))
	}
	tc := parsed.ToolCalls[0]
	if tc.Name != "read_file" {
		t.Errorf("name: %q", tc.Name)
	}
	if tc.ToolCallID != "tc-123" {
		t.Errorf("id: %q", tc.ToolCallID)
	}
	if tc.RawArgs != `{"path":"/tmp/test.txt"}` {
		t.Errorf("args: %q", tc.RawArgs)
	}
}

func TestParseResponse_DebuggingFallback(t *testing.T) {
	// Text is empty but debuggingOnlyChatPrompt has length-prefixed content
	resp := &pb.StreamUnifiedChatWithToolsResponse{
		DebuggingOnlyChatPrompt: "\x0a\x05hello",
	}
	data, _ := proto.Marshal(resp)

	parsed := ParseResponse(data)
	if parsed.Text != "hello" {
		t.Errorf("expected 'hello' from debugging fallback, got %q", parsed.Text)
	}
}

func TestParseResponse_EmptyData(t *testing.T) {
	// Empty protobuf is valid
	parsed := ParseResponse([]byte{})
	if parsed.Text != "" {
		t.Errorf("expected empty text for empty data, got %q", parsed.Text)
	}
}

func TestParseResponse_InvalidData(t *testing.T) {
	// Invalid protobuf → binary extraction fallback
	data := []byte{0xFF, 0xFF, 0xFF}
	parsed := ParseResponse(data)
	// Should not panic, may return empty
	_ = parsed
}

// TestParseResponse_ToolCallAtField1 verifies that tool calls encoded as a
// nested message at field 1 (where the schema declares string text) are detected.
// This matches Cursor's actual wire format where ClientSideToolV2Call arrives at field 1.
func TestParseResponse_ToolCallAtField1(t *testing.T) {
	// Step 1: Marshal a ClientSideToolV2Call
	tc := &pb.ClientSideToolV2Call{
		Tool:       pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE,
		ToolCallId: "0_tool_abc123",
		Name:       "read_file",
		RawArgs:    `{"path":"/etc/hostname"}`,
	}
	tcBytes, err := proto.Marshal(tc)
	if err != nil {
		t.Fatal(err)
	}

	// Step 2: Manually encode as field 1 (length-delimited) in the outer message.
	// This simulates what Cursor actually sends — a nested message at field 1
	// instead of a string.
	var data []byte
	data = protowire.AppendTag(data, 1, protowire.BytesType)
	data = protowire.AppendBytes(data, tcBytes)

	// Step 3: ParseResponse should detect this as a tool call, not text
	parsed := ParseResponse(data)
	if len(parsed.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d (text=%q)", len(parsed.ToolCalls), parsed.Text)
	}
	got := parsed.ToolCalls[0]
	if got.Tool != 5 {
		t.Errorf("tool: got %d, want 5", got.Tool)
	}
	if got.ToolCallID != "0_tool_abc123" {
		t.Errorf("tool_call_id: got %q", got.ToolCallID)
	}
	if got.Name != "read_file" {
		t.Errorf("name: got %q", got.Name)
	}
	if got.RawArgs != `{"path":"/etc/hostname"}` {
		t.Errorf("raw_args: got %q", got.RawArgs)
	}
	if parsed.Text != "" {
		t.Errorf("text should be empty when tool call detected, got %q", parsed.Text)
	}
}

// TestParseResponse_RealTextNotMisdetected verifies that normal text at field 1
// is not misidentified as a tool call.
func TestParseResponse_RealTextNotMisdetected(t *testing.T) {
	resp := &pb.StreamUnifiedChatWithToolsResponse{
		Text: "I'll read the file for you now.",
	}
	data, _ := proto.Marshal(resp)

	parsed := ParseResponse(data)
	if parsed.Text != "I'll read the file for you now." {
		t.Errorf("text: got %q", parsed.Text)
	}
	if len(parsed.ToolCalls) != 0 {
		t.Errorf("expected no tool calls, got %d", len(parsed.ToolCalls))
	}
}

func TestExtractLengthPrefixedStrings(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "single string",
			input: "\x0a\x05hello",
			want:  "hello",
		},
		{
			name:  "multiple strings",
			input: "\x0a\x05hello\x0a\x05world",
			want:  "helloworld",
		},
		{
			name:  "empty",
			input: "",
			want:  "",
		},
		{
			name:  "skip UUID",
			input: "\x0a\x24" + "550e8400-e29b-41d4-a716-446655440000",
			want:  "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractLengthPrefixedStrings(tc.input)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsPrintableText(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"hello", true},
		{"Hello World 123!", true},
		{"", false},
		{"\x00\x01", false},
		{"\n\t", false},
		{"日本語", true},
		{"abc\x01def", false},
	}
	for _, tc := range tests {
		got := isPrintableText(tc.input)
		if got != tc.want {
			t.Errorf("isPrintableText(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestIsUUID(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"550e8400-e29b-41d4-a716-446655440000", true},
		{"not-a-uuid", false},
		{"550e8400-e29b-41d4-a716-44665544000", false},  // too short
		{"550e8400-e29b-41d4-a716-4466554400000", false}, // too long
		{"550e8400xe29b-41d4-a716-446655440000", false},  // wrong separator
		{"ZZZZZZZZ-e29b-41d4-a716-446655440000", false},  // invalid hex
		{"550E8400-E29B-41D4-A716-446655440000", true},   // uppercase valid
	}
	for _, tc := range tests {
		got := isUUID(tc.input)
		if got != tc.want {
			t.Errorf("isUUID(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}
