package protocol

import (
	"regexp"
	"strings"

	pb "cursor2api/gen/cursorpb"
)

var toolIDRegex = regexp.MustCompile(`toolu_bdrk_[a-zA-Z0-9]{24,28}`)
var jsonParamRegex = regexp.MustCompile(`\{[^{}]*"[a-z_]+":\s*[^{}]+\}`)

// ToolToName maps tool enum values to their canonical name string.
var ToolToName = map[int32]string{
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_LIST_DIR):                "list_dir",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE):               "read_file",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_EDIT_FILE):               "edit_file",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RIPGREP_SEARCH):          "grep_search",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RUN_TERMINAL_COMMAND_V2): "run_terminal_cmd",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_FILE_SEARCH):             "file_search",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_DELETE_FILE):             "delete_file",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_WEB_SEARCH):              "web_search",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_GLOB_FILE_SEARCH):        "glob_file_search",
	int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_SEMANTIC_SEARCH_FULL):    "codebase_search",
}

// NameToTool maps tool name strings to their ClientSideToolV2 enum values.
var NameToTool = map[string]int32{
	"list_dir":             int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_LIST_DIR),
	"read_file":            int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE),
	"edit_file":            int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_EDIT_FILE),
	"grep_search":          int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RIPGREP_SEARCH),
	"ripgrep_search":       int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RIPGREP_SEARCH),
	"run_terminal_cmd":     int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RUN_TERMINAL_COMMAND_V2),
	"run_terminal_command": int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RUN_TERMINAL_COMMAND_V2),
	"file_search":          int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_FILE_SEARCH),
	"delete_file":          int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_DELETE_FILE),
	"web_search":           int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_WEB_SEARCH),
	"glob_file_search":     int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_GLOB_FILE_SEARCH),
	"codebase_search":      int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_SEMANTIC_SEARCH_FULL),
}

// ParseToolCallsFromText extracts tool calls from raw response text using regex.
// This is the fallback when protobuf decoding doesn't find tool calls.
func ParseToolCallsFromText(text string) []ToolCall {
	ids := toolIDRegex.FindAllString(text, -1)
	if len(ids) == 0 {
		return nil
	}

	// Deduplicate IDs
	seen := make(map[string]bool)
	var uniqueIDs []string
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			uniqueIDs = append(uniqueIDs, id)
		}
	}

	var toolCalls []ToolCall
	for _, toolCallID := range uniqueIDs {
		idx := strings.Index(text, toolCallID)
		end := idx + 500
		if end > len(text) {
			end = len(text)
		}
		context := text[idx:end]

		var toolName string
		var toolEnum int32
		for name, enum := range NameToTool {
			if strings.Contains(strings.ToLower(context), name) {
				toolName = name
				toolEnum = enum
				break
			}
		}

		if toolName == "" {
			continue
		}

		rawArgs := ""
		if m := jsonParamRegex.FindString(context); m != "" {
			rawArgs = m
		}

		if rawArgs != "" {
			toolCalls = append(toolCalls, ToolCall{
				Tool:       toolEnum,
				ToolCallID: toolCallID,
				Name:       toolName,
				RawArgs:    rawArgs,
			})
		}
	}

	return toolCalls
}
