package protocol

import (
	pb "cursor2api/gen/cursorpb"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// ParsedResponse holds extracted text, thinking, and tool calls from a response frame.
type ParsedResponse struct {
	Text      string
	Thinking  string
	ToolCalls []ToolCall
}

// ToolCall represents a decoded tool call from the response.
type ToolCall struct {
	Tool       int32
	ToolCallID string
	Name       string
	RawArgs    string
}

// ParseResponse decodes a ConnectRPC response payload (already decompressed)
// into text, thinking content, and tool calls.
func ParseResponse(data []byte) ParsedResponse {
	var result ParsedResponse

	resp := &pb.StreamUnifiedChatWithToolsResponse{}
	if err := proto.Unmarshal(data, resp); err != nil {
		// proto.Unmarshal fails when field 1 contains a nested message
		// (ClientSideToolV2Call) because the schema declares it as string
		// and the bytes aren't valid UTF-8. Try tool call extraction first.
		if tc := tryParseToolCallFromRaw(data); tc != nil {
			result.ToolCalls = append(result.ToolCalls, *tc)
			return result
		}
		result.Text = extractTextFromBinary(data)
		return result
	}

	// Field 1 in the wire format is shared between text (string) and tool calls
	// (nested message). proto.Unmarshal always decodes it as string since that's
	// what the schema declares. Try parsing the raw bytes as a tool call first.
	if resp.Text != "" {
		if tc := tryParseToolCall([]byte(resp.Text)); tc != nil {
			result.ToolCalls = append(result.ToolCalls, *tc)
		} else {
			result.Text = resp.Text
		}
	}

	// Also check raw field 1 bytes directly — protobuf may have mangled
	// non-UTF-8 bytes when storing into a string field.
	if len(result.ToolCalls) == 0 {
		if tc := tryParseToolCallFromRaw(data); tc != nil {
			result.ToolCalls = append(result.ToolCalls, *tc)
			result.Text = "" // clear any garbled text
		}
	}

	// If text is empty, try debuggingOnlyChatPrompt fallback
	if result.Text == "" && len(result.ToolCalls) == 0 && resp.DebuggingOnlyChatPrompt != "" {
		result.Text = extractLengthPrefixedStrings(resp.DebuggingOnlyChatPrompt)
	}

	// Extract thinking
	if resp.Thinking != nil {
		result.Thinking = resp.Thinking.Content
	}

	// Extract tool call v2 (field 36 — standard path)
	if resp.ToolCallV2 != nil {
		tc := resp.ToolCallV2
		result.ToolCalls = append(result.ToolCalls, ToolCall{
			Tool:       int32(tc.Tool),
			ToolCallID: tc.ToolCallId,
			Name:       tc.Name,
			RawArgs:    tc.RawArgs,
		})
	}

	return result
}

// tryParseToolCall attempts to unmarshal bytes as a ClientSideToolV2Call.
// Returns nil if the data doesn't represent a valid tool call.
func tryParseToolCall(data []byte) *ToolCall {
	tc := &pb.ClientSideToolV2Call{}
	if err := proto.Unmarshal(data, tc); err != nil {
		return nil
	}
	if tc.Tool == 0 || tc.ToolCallId == "" {
		return nil
	}
	return &ToolCall{
		Tool:       int32(tc.Tool),
		ToolCallID: tc.ToolCallId,
		Name:       tc.Name,
		RawArgs:    tc.RawArgs,
	}
}

// tryParseToolCallFromRaw extracts field 1's raw bytes using protowire and
// tries to parse as ClientSideToolV2Call. This handles cases where proto's
// string coercion may have lost bytes.
func tryParseToolCallFromRaw(data []byte) *ToolCall {
	remaining := data
	for len(remaining) > 0 {
		num, wtype, n := protowire.ConsumeTag(remaining)
		if n < 0 {
			break
		}
		remaining = remaining[n:]

		switch wtype {
		case protowire.BytesType:
			v, vn := protowire.ConsumeBytes(remaining)
			if vn < 0 {
				return nil
			}
			if num == 1 {
				return tryParseToolCall(v)
			}
			remaining = remaining[vn:]
		case protowire.VarintType:
			_, vn := protowire.ConsumeVarint(remaining)
			if vn < 0 {
				return nil
			}
			remaining = remaining[vn:]
		case protowire.Fixed32Type:
			_, vn := protowire.ConsumeFixed32(remaining)
			if vn < 0 {
				return nil
			}
			remaining = remaining[vn:]
		case protowire.Fixed64Type:
			_, vn := protowire.ConsumeFixed64(remaining)
			if vn < 0 {
				return nil
			}
			remaining = remaining[vn:]
		default:
			return nil
		}
	}
	return nil
}

// extractLengthPrefixedStrings extracts text fragments from debuggingOnlyChatPrompt.
// Pattern: \n<len><text> where len is a single byte, text is printable ASCII/Unicode.
func extractLengthPrefixedStrings(raw string) string {
	var result []byte
	for i := 0; i < len(raw)-2; i++ {
		if raw[i] == 0x0a { // \n prefix
			length := int(raw[i+1])
			if length > 0 && length < 200 && i+2+length <= len(raw) {
				text := raw[i+2 : i+2+length]
				if isPrintableText(text) && !isUUID(text) {
					result = append(result, text...)
					i += 1 + length
				}
			}
		}
	}
	return string(result)
}

// extractTextFromBinary is the fallback for when protobuf decoding fails entirely.
func extractTextFromBinary(data []byte) string {
	var result []byte
	for i := 0; i < len(data)-2; i++ {
		if data[i] == 0x0a { // \n prefix
			length := int(data[i+1])
			if length > 0 && length < 100 && i+2+length <= len(data) {
				text := string(data[i+2 : i+2+length])
				if isPrintableText(text) {
					result = append(result, text...)
					i += 1 + length
				}
			}
		}
	}
	return string(result)
}

func isPrintableText(s string) bool {
	for _, r := range s {
		if r < 0x20 || (r > 0x7E && r < 0x00A0) {
			return false
		}
	}
	return len(s) > 0
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
