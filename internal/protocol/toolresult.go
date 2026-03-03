package protocol

import "encoding/binary"

// EncodeToolResultFrame encodes a tool result into a ConnectRPC-framed protobuf
// message suitable for sending on a bidi stream.
//
// Wire format:
//
//	StreamUnifiedChatWithToolsRequest {
//	  field 2 (ClientSideToolV2Result) = {
//	    field 1 (tool): varint enum
//	    field 35 (tool_call_id): string
//	    field N (tool-specific result): { field 1: content string }
//	  }
//	}
func EncodeToolResultFrame(toolEnum int32, toolCallID string, content string) []byte {
	result := encodeClientSideToolV2Result(toolEnum, toolCallID, content)
	// Wrap in StreamUnifiedChatWithToolsRequest field 2
	msg := pbEncodeField(2, pbWireLengthDelimited, result)
	return EncodeFrame(msg, false)
}

func encodeClientSideToolV2Result(toolEnum int32, toolCallID string, content string) []byte {
	var buf []byte
	// Field 1: tool (varint)
	buf = append(buf, pbEncodeField(1, pbWireVarint, pbEncodeVarint(uint64(toolEnum)))...)
	// Field 35: tool_call_id (length-delimited string)
	buf = append(buf, pbEncodeField(35, pbWireLengthDelimited, []byte(toolCallID))...)
	// Tool-specific result at the appropriate field number
	resultField := toolResultFieldNumber(toolEnum)
	resultData := pbEncodeField(1, pbWireLengthDelimited, []byte(content))
	buf = append(buf, pbEncodeField(resultField, pbWireLengthDelimited, resultData)...)
	return buf
}

const (
	pbWireVarint          = 0
	pbWireLengthDelimited = 2
)

func pbEncodeField(fieldNum int, wireType int, value []byte) []byte {
	tag := uint64(fieldNum<<3 | wireType)
	if wireType == pbWireVarint {
		return append(pbEncodeVarint(tag), value...)
	}
	buf := pbEncodeVarint(tag)
	buf = append(buf, pbEncodeVarint(uint64(len(value)))...)
	buf = append(buf, value...)
	return buf
}

func pbEncodeVarint(v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append([]byte(nil), buf[:n]...)
}

// toolResultFieldNumber maps a ClientSideToolV2 enum to its result field number
// within ClientSideToolV2Result. Derived from the reference JS implementation.
func toolResultFieldNumber(toolEnum int32) int {
	switch toolEnum {
	case 1: // READ_SEMSEARCH_FILES
		return 2
	case 3: // RIPGREP_SEARCH
		return 4
	case 5: // READ_FILE
		return 6
	case 6: // LIST_DIR
		return 9
	case 7: // EDIT_FILE
		return 10
	case 8: // FILE_SEARCH
		return 11
	case 9: // SEMANTIC_SEARCH_FULL
		return 18
	case 11: // DELETE_FILE
		return 20
	case 12: // REAPPLY
		return 21
	case 15: // RUN_TERMINAL_COMMAND_V2
		return 24
	case 16: // FETCH_RULES
		return 25
	case 18: // WEB_SEARCH
		return 27
	case 19: // MCP
		return 28
	case 23: // SEARCH_SYMBOLS
		return 32
	case 31: // GO_TO_DEFINITION
		return 40
	case 42: // GLOB_FILE_SEARCH
		return 51
	default:
		return 6 // default to read_file_result
	}
}
