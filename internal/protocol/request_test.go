package protocol

import (
	"encoding/binary"
	"testing"

	pb "cursor2api/gen/cursorpb"

	"google.golang.org/protobuf/proto"
)

func TestBuildChatRequest_SingleMessage(t *testing.T) {
	msgs := []SimpleMessage{{Role: "user", Content: "hello"}}
	body, compressed, err := BuildChatRequest(msgs, "test-model", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if compressed {
		t.Error("single message should not be compressed")
	}
	if body[0] != 0x00 {
		t.Errorf("expected uncompressed frame (0x00), got 0x%02x", body[0])
	}

	// Verify protobuf can be decoded
	length := binary.BigEndian.Uint32(body[1:5])
	payload := body[5 : 5+length]
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	if err := proto.Unmarshal(payload, req); err != nil {
		t.Fatal(err)
	}
	if len(req.Request.Messages) != 1 {
		t.Errorf("expected 1 message, got %d", len(req.Request.Messages))
	}
	if req.Request.Messages[0].Content != "hello" {
		t.Errorf("expected 'hello', got %q", req.Request.Messages[0].Content)
	}
	if req.Request.Model.Name != "test-model" {
		t.Errorf("expected 'test-model', got %q", req.Request.Model.Name)
	}
}

func TestBuildChatRequest_ThreeMessages_Compressed(t *testing.T) {
	msgs := []SimpleMessage{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
		{Role: "user", Content: "how are you?"},
	}
	body, compressed, err := BuildChatRequest(msgs, "model", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !compressed {
		t.Error("3+ messages should be compressed")
	}
	if body[0] != 0x01 {
		t.Errorf("expected compressed frame (0x01), got 0x%02x", body[0])
	}

	// Verify decompression works
	frames, _ := ParseFrames(body)
	if len(frames) != 1 {
		t.Fatalf("expected 1 frame, got %d", len(frames))
	}
	data, err := DecompressFrame(frames[0])
	if err != nil {
		t.Fatal(err)
	}
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	if err := proto.Unmarshal(data, req); err != nil {
		t.Fatal(err)
	}
	if len(req.Request.Messages) != 3 {
		t.Errorf("expected 3 messages, got %d", len(req.Request.Messages))
	}
}

func TestBuildChatRequest_SystemMessage(t *testing.T) {
	msgs := []SimpleMessage{
		{Role: "system", Content: "You are helpful"},
		{Role: "user", Content: "hi"},
	}
	body, _, err := BuildChatRequest(msgs, "model", false, nil)
	if err != nil {
		t.Fatal(err)
	}

	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	// System message should be filtered into instruction, not messages
	if len(req.Request.Messages) != 1 {
		t.Errorf("expected 1 message (system filtered out), got %d", len(req.Request.Messages))
	}
	if req.Request.Instruction.Instruction != "You are helpful" {
		t.Errorf("instruction not set, got %q", req.Request.Instruction.Instruction)
	}
}

func TestBuildChatRequest_MultipleSystemMessages(t *testing.T) {
	msgs := []SimpleMessage{
		{Role: "system", Content: "Line 1"},
		{Role: "system", Content: "Line 2"},
		{Role: "user", Content: "hi"},
	}
	body, _, err := BuildChatRequest(msgs, "model", false, nil)
	if err != nil {
		t.Fatal(err)
	}

	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	if req.Request.Instruction.Instruction != "Line 1\nLine 2" {
		t.Errorf("multiple system messages should concatenate, got %q", req.Request.Instruction.Instruction)
	}
}

func TestBuildChatRequest_AgentMode(t *testing.T) {
	msgs := []SimpleMessage{{Role: "user", Content: "do stuff"}}
	tools := []pb.ClientSideToolV2{pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE}
	body, _, err := BuildChatRequest(msgs, "model", true, tools)
	if err != nil {
		t.Fatal(err)
	}

	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	if !req.Request.IsAgentic {
		t.Error("expected isAgentic=true")
	}
	if len(req.Request.SupportedTools) != 1 {
		t.Errorf("expected 1 tool, got %d", len(req.Request.SupportedTools))
	}
}

func TestBuildChatRequest_NonAgentMode(t *testing.T) {
	msgs := []SimpleMessage{{Role: "user", Content: "hello"}}
	body, _, err := BuildChatRequest(msgs, "model", false, nil)
	if err != nil {
		t.Fatal(err)
	}

	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	if req.Request.IsAgentic {
		t.Error("expected isAgentic=false for non-agent mode")
	}
}

func TestBuildChatRequest_RoleMapping(t *testing.T) {
	msgs := []SimpleMessage{
		{Role: "user", Content: "q"},
		{Role: "assistant", Content: "a"},
	}
	body, _, err := BuildChatRequest(msgs, "model", false, nil)
	if err != nil {
		t.Fatal(err)
	}

	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	if req.Request.Messages[0].Role != 1 {
		t.Errorf("user role should be 1, got %d", req.Request.Messages[0].Role)
	}
	if req.Request.Messages[1].Role != 2 {
		t.Errorf("assistant role should be 2, got %d", req.Request.Messages[1].Role)
	}
}

func TestBuildChatRequest_HasMetadata(t *testing.T) {
	msgs := []SimpleMessage{{Role: "user", Content: "hi"}}
	body, _, _ := BuildChatRequest(msgs, "model", false, nil)

	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	if req.Request.Metadata == nil {
		t.Fatal("metadata should not be nil")
	}
	if req.Request.Metadata.Os == "" {
		t.Error("metadata.Os should be set")
	}
	if req.Request.ConversationId == "" {
		t.Error("conversationId should be set")
	}
}

func TestBuildChatRequest_CompressionThreshold(t *testing.T) {
	// 2 messages: no compression
	msgs2 := []SimpleMessage{
		{Role: "user", Content: "a"},
		{Role: "assistant", Content: "b"},
	}
	_, compressed2, _ := BuildChatRequest(msgs2, "m", false, nil)
	if compressed2 {
		t.Error("2 messages should not compress")
	}

	// 3 messages: compressed
	msgs3 := []SimpleMessage{
		{Role: "user", Content: "a"},
		{Role: "assistant", Content: "b"},
		{Role: "user", Content: "c"},
	}
	_, compressed3, _ := BuildChatRequest(msgs3, "m", false, nil)
	if !compressed3 {
		t.Error("3 messages should compress")
	}

	// system + 2 user = 2 non-system messages, no compression
	msgsSys := []SimpleMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "a"},
		{Role: "assistant", Content: "b"},
	}
	_, compressedSys, _ := BuildChatRequest(msgsSys, "m", false, nil)
	if compressedSys {
		t.Error("system messages shouldn't count toward compression threshold")
	}
}

func TestBuildChatRequest_ChatModeEnum(t *testing.T) {
	// Non-agent: chatModeEnum = 1 for user messages
	msgs := []SimpleMessage{{Role: "user", Content: "hi"}}
	body, _, _ := BuildChatRequest(msgs, "m", false, nil)
	frames, _ := ParseFrames(body)
	data, _ := DecompressFrame(frames[0])
	req := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data, req)

	if req.Request.Messages[0].ChatModeEnum != 1 {
		t.Errorf("non-agent user chatModeEnum should be 1, got %d", req.Request.Messages[0].ChatModeEnum)
	}

	// Agent: chatModeEnum = 3
	body2, _, _ := BuildChatRequest(msgs, "m", true, nil)
	frames2, _ := ParseFrames(body2)
	data2, _ := DecompressFrame(frames2[0])
	req2 := &pb.StreamUnifiedChatWithToolsRequest{}
	proto.Unmarshal(data2, req2)

	if req2.Request.Messages[0].ChatModeEnum != 3 {
		t.Errorf("agent user chatModeEnum should be 3, got %d", req2.Request.Messages[0].ChatModeEnum)
	}
}
