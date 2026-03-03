package protocol

import (
	"testing"
)

func TestParseToolCallsFromText_Single(t *testing.T) {
	// Regex requires toolu_bdrk_ prefix with 24-28 alphanumeric chars
	text := `<tool_call>
toolu_bdrk_abcdefghijklmnopqrstuvwx
read_file
{"relative_workspace_path": "/tmp/test.txt"}
</tool_call>`

	calls := ParseToolCallsFromText(text)
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].ToolCallID != "toolu_bdrk_abcdefghijklmnopqrstuvwx" {
		t.Errorf("id: %q", calls[0].ToolCallID)
	}
	if calls[0].Name != "read_file" {
		t.Errorf("name: %q", calls[0].Name)
	}
}

func TestParseToolCallsFromText_Multiple(t *testing.T) {
	text := `Some text before
toolu_bdrk_AAAABBBBCCCCDDDDEEEEFFFFGG read_file {"relative_workspace_path": "a.txt"}
Middle text
toolu_bdrk_HHHHIIIIJJJJKKKKLLLLMMMMNN list_dir {"relative_workspace_path": "/tmp"}`

	calls := ParseToolCallsFromText(text)
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(calls))
	}
	if calls[0].ToolCallID != "toolu_bdrk_AAAABBBBCCCCDDDDEEEEFFFFGG" {
		t.Errorf("first id: %q", calls[0].ToolCallID)
	}
	if calls[1].ToolCallID != "toolu_bdrk_HHHHIIIIJJJJKKKKLLLLMMMMNN" {
		t.Errorf("second id: %q", calls[1].ToolCallID)
	}
}

func TestParseToolCallsFromText_NoToolCalls(t *testing.T) {
	calls := ParseToolCallsFromText("just regular text without any tool calls")
	if len(calls) != 0 {
		t.Errorf("expected 0 calls, got %d", len(calls))
	}
}

func TestParseToolCallsFromText_ToolEnumMapping(t *testing.T) {
	text := `toolu_bdrk_aAbBcCdDeEfFgGhHiIjJkKlL grep_search {"pattern": "test"}`

	calls := ParseToolCallsFromText(text)
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	expected := NameToTool["grep_search"]
	if calls[0].Tool != expected {
		t.Errorf("expected tool %d, got %d", expected, calls[0].Tool)
	}
}

func TestParseToolCallsFromText_Empty(t *testing.T) {
	calls := ParseToolCallsFromText("")
	if len(calls) != 0 {
		t.Errorf("expected 0 calls for empty string, got %d", len(calls))
	}
}

func TestNameToTool_ContainsExpectedEntries(t *testing.T) {
	expected := []string{
		"list_dir",
		"read_file",
		"edit_file",
		"grep_search",
		"run_terminal_command",
		"file_search",
		"delete_file",
		"glob_file_search",
	}
	for _, name := range expected {
		if _, ok := NameToTool[name]; !ok {
			t.Errorf("NameToTool missing %q", name)
		}
	}
}
