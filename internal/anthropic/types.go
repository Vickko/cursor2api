package anthropic

import (
	"encoding/json"
	"fmt"
)

// MessagesRequest is the Anthropic Messages API request body.
type MessagesRequest struct {
	Model         string          `json:"model"`
	Messages      []Message       `json:"messages"`
	MaxTokens     int             `json:"max_tokens"`
	System        json.RawMessage `json:"system,omitempty"`
	Stream        bool            `json:"stream"`
	Temperature   *float64        `json:"temperature,omitempty"`
	TopP          *float64        `json:"top_p,omitempty"`
	TopK          *int            `json:"top_k,omitempty"`
	StopSequences []string        `json:"stop_sequences,omitempty"`
	Tools         []Tool          `json:"tools,omitempty"`
	ToolChoice    json.RawMessage `json:"tool_choice,omitempty"`
	Thinking      *ThinkingConfig `json:"thinking,omitempty"`
	Metadata      json.RawMessage `json:"metadata,omitempty"`
}

// ThinkingConfig controls extended thinking behavior.
type ThinkingConfig struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

// Message is an Anthropic conversation message with polymorphic content.
type Message struct {
	Role    string         `json:"role"`
	Content MessageContent `json:"content"`
}

// MessageContent holds either a plain string or a slice of ContentBlocks.
type MessageContent struct {
	Text   string         // set when content is a plain string
	Blocks []ContentBlock // set when content is an array of blocks
}

func (mc *MessageContent) UnmarshalJSON(data []byte) error {
	// Try string first
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		mc.Text = s
		return nil
	}
	// Try array of content blocks
	var blocks []ContentBlock
	if err := json.Unmarshal(data, &blocks); err != nil {
		return fmt.Errorf("content must be string or array of content blocks: %w", err)
	}
	mc.Blocks = blocks
	return nil
}

func (mc MessageContent) MarshalJSON() ([]byte, error) {
	if mc.Blocks != nil {
		return json.Marshal(mc.Blocks)
	}
	return json.Marshal(mc.Text)
}

// IsString reports whether the content is a plain string.
func (mc *MessageContent) IsString() bool {
	return mc.Blocks == nil
}

// GetText returns the text content — either the plain string or concatenated text blocks.
// tool_use blocks are formatted as text so prior tool call history is preserved.
func (mc *MessageContent) GetText() string {
	if mc.IsString() {
		return mc.Text
	}
	var text string
	for _, b := range mc.Blocks {
		switch b.Type {
		case "text":
			text += b.Text
		case "tool_use":
			input := string(b.Input)
			if input == "" {
				input = "{}"
			}
			text += fmt.Sprintf("[tool_use: %s(%s) id=%s]", b.Name, input, b.ID)
		case "tool_result":
			if b.Content != "" {
				text += b.Content
			}
		}
	}
	return text
}

// ContentBlock is a polymorphic block within a message's content array.
type ContentBlock struct {
	Type        string          `json:"type"`
	Text        string          `json:"text,omitempty"`
	ID          string          `json:"id,omitempty"`           // tool_use id
	Name        string          `json:"name,omitempty"`         // tool_use name
	Input       json.RawMessage `json:"input,omitempty"`        // tool_use input
	ToolUseID   string          `json:"tool_use_id,omitempty"`  // tool_result
	Content     string          `json:"content,omitempty"`      // tool_result content (simplified: string only)
	IsError     bool            `json:"is_error,omitempty"`     // tool_result error flag
	Thinking    string          `json:"thinking,omitempty"`     // thinking block content
	InputSchema json.RawMessage `json:"input_schema,omitempty"` // for tool definition
}

// Tool defines an Anthropic tool.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// --- Response types ---

// MessagesResponse is the Anthropic non-streaming response.
type MessagesResponse struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Role         string          `json:"role"`
	Content      []ResponseBlock `json:"content"`
	Model        string          `json:"model"`
	StopReason   *string         `json:"stop_reason"`
	StopSequence *string         `json:"stop_sequence"`
	Usage        Usage           `json:"usage"`
}

// ResponseBlock is a block in the response content array.
type ResponseBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
	Thinking string          `json:"thinking,omitempty"`
}

// Usage reports token consumption.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// --- SSE event types ---

// MessageStartEvent is sent at the beginning of a streamed response.
type MessageStartEvent struct {
	Type    string               `json:"type"`
	Message MessageStartPayload  `json:"message"`
}

type MessageStartPayload struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Role         string          `json:"role"`
	Content      []ResponseBlock `json:"content"`
	Model        string          `json:"model"`
	StopReason   *string         `json:"stop_reason"`
	StopSequence *string         `json:"stop_sequence"`
	Usage        Usage           `json:"usage"`
}

// ContentBlockStartEvent signals the start of a new content block.
type ContentBlockStartEvent struct {
	Type         string        `json:"type"`
	Index        int           `json:"index"`
	ContentBlock ResponseBlock `json:"content_block"`
}

// ContentBlockDeltaEvent carries incremental content.
type ContentBlockDeltaEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Delta Delta  `json:"delta"`
}

// Delta carries incremental content within a ContentBlockDeltaEvent.
type Delta struct {
	Type          string          `json:"type"`
	Text          string          `json:"text,omitempty"`
	Thinking      string          `json:"thinking,omitempty"`
	PartialJSON   string          `json:"partial_json,omitempty"`
}

// ContentBlockStopEvent signals the end of a content block.
type ContentBlockStopEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
}

// MessageDeltaEvent carries end-of-message metadata.
type MessageDeltaEvent struct {
	Type  string            `json:"type"`
	Delta MessageDeltaData  `json:"delta"`
	Usage *MessageDeltaUsage `json:"usage,omitempty"`
}

type MessageDeltaData struct {
	StopReason   *string `json:"stop_reason"`
	StopSequence *string `json:"stop_sequence"`
}

type MessageDeltaUsage struct {
	OutputTokens int `json:"output_tokens"`
}

// MessageStopEvent signals the end of the streamed message.
type MessageStopEvent struct {
	Type string `json:"type"`
}

// PingEvent is a keep-alive event.
type PingEvent struct {
	Type string `json:"type"`
}

// ErrorResponse is the Anthropic error format.
type ErrorResponse struct {
	Type  string     `json:"type"`
	Error ErrorBody  `json:"error"`
}

type ErrorBody struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// SystemBlock represents a system prompt block (when system is an array).
type SystemBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ParseSystemPrompt extracts the system prompt from the raw JSON field.
// It handles both string and array-of-blocks formats.
func ParseSystemPrompt(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// Try string
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	// Try array of blocks
	var blocks []SystemBlock
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var text string
		for _, b := range blocks {
			if b.Type == "text" {
				if text != "" {
					text += "\n"
				}
				text += b.Text
			}
		}
		return text
	}
	return ""
}
