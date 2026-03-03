package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	pb "cursor2api/gen/cursorpb"
	"cursor2api/internal/anthropic"
	"cursor2api/internal/protocol"

	"github.com/google/uuid"
)

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)

	var req anthropic.MessagesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAnthropicError(w, http.StatusBadRequest, "invalid_request_error", "Invalid JSON body")
		return
	}

	if req.MaxTokens <= 0 {
		writeAnthropicError(w, http.StatusBadRequest, "invalid_request_error", "max_tokens is required and must be > 0")
		return
	}
	if len(req.Messages) == 0 {
		writeAnthropicError(w, http.StatusBadRequest, "invalid_request_error", "messages must be a non-empty array")
		return
	}

	authToken, ok := s.resolveAuthToken(r)
	if !ok {
		writeAnthropicError(w, http.StatusUnauthorized, "authentication_error", "Missing or unconfigured auth token")
		return
	}

	agentMode := len(req.Tools) > 0
	if agentMode {
		s.handleAnthropicAgent(w, r, req, authToken)
		return
	}

	s.handleAnthropicNonAgent(w, r, req, authToken)
}

// handleAnthropicNonAgent handles requests without tools.
func (s *Server) handleAnthropicNonAgent(w http.ResponseWriter, r *http.Request, req anthropic.MessagesRequest, authToken string) {
	messages := convertAnthropicToSimple(req)

	body, compressed, err := protocol.BuildChatRequest(messages, req.Model, false, nil)
	if err != nil {
		slog.Error("build anthropic request failed", "err", err)
		writeAnthropicError(w, http.StatusInternalServerError, "api_error", "Failed to build request")
		return
	}

	var extra map[string]string
	if compressed {
		extra = map[string]string{"connect-content-encoding": "gzip"}
	}
	resp, err := s.doStreamRequest(r.Context(), authToken, body, extra)
	if err != nil {
		slog.Error("cursor request failed", "err", err)
		writeAnthropicError(w, http.StatusBadGateway, "api_error", "Failed to connect to Cursor API")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		errBody, _ := io.ReadAll(resp.Body)
		writeAnthropicError(w, resp.StatusCode, "api_error", fmt.Sprintf("%s: %s", resp.Status, string(errBody)))
		return
	}

	msgID := "msg_" + uuid.New().String()
	if req.Stream {
		s.anthropicStreamResponse(w, resp.Body, req.Model, msgID)
	} else {
		s.anthropicNonStreamResponse(w, resp.Body, req.Model, msgID)
	}
}

// convertAnthropicToSimple converts an Anthropic MessagesRequest into SimpleMessages.
func convertAnthropicToSimple(req anthropic.MessagesRequest) []protocol.SimpleMessage {
	var messages []protocol.SimpleMessage

	// System prompt
	if sys := anthropic.ParseSystemPrompt(req.System); sys != "" {
		messages = append(messages, protocol.SimpleMessage{Role: "system", Content: sys})
	}

	for _, m := range req.Messages {
		text := m.Content.GetText()
		messages = append(messages, protocol.SimpleMessage{Role: m.Role, Content: text})
	}

	return messages
}

// --- Non-agent streaming ---

func (s *Server) anthropicStreamResponse(w http.ResponseWriter, body io.Reader, model string, msgID string) {
	sse := NewAnthropicSSEWriter(w)

	// message_start
	if sse.WriteEvent("message_start", anthropic.MessageStartEvent{
		Type: "message_start",
		Message: anthropic.MessageStartPayload{
			ID:      msgID,
			Type:    "message",
			Role:    "assistant",
			Content: []anthropic.ResponseBlock{},
			Model:   model,
			Usage:   anthropic.Usage{InputTokens: 0, OutputTokens: 0},
		},
	}) != nil {
		return
	}

	sse.WriteEvent("ping", anthropic.PingEvent{Type: "ping"})

	blockIndex := 0
	thinkingOpen := false
	textOpen := false
	writeFailed := false

	if err := readAllFrames(body, func(f protocol.Frame) bool {
		if f.IsJSONFrame() {
			if errMsg := protocol.ExtractJSONError(f); errMsg != "" {
				slog.Error("cursor API error in anthropic stream", "msg", errMsg)
			}
			return true
		}

		data, derr := protocol.DecompressFrame(f)
		if derr != nil {
			return true
		}

		parsed := protocol.ParseResponse(data)

		// Thinking content → native thinking block
		if parsed.Thinking != "" {
			if !thinkingOpen {
				if sse.WriteEvent("content_block_start", anthropic.ContentBlockStartEvent{
					Type:         "content_block_start",
					Index:        blockIndex,
					ContentBlock: anthropic.ResponseBlock{Type: "thinking", Thinking: ""},
				}) != nil {
					writeFailed = true
					return false
				}
				thinkingOpen = true
			}
			if sse.WriteEvent("content_block_delta", anthropic.ContentBlockDeltaEvent{
				Type:  "content_block_delta",
				Index: blockIndex,
				Delta: anthropic.Delta{Type: "thinking_delta", Thinking: parsed.Thinking},
			}) != nil {
				writeFailed = true
				return false
			}
		}

		// Text content → text block
		if parsed.Text != "" {
			if thinkingOpen {
				sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
					Type: "content_block_stop", Index: blockIndex,
				})
				blockIndex++
				thinkingOpen = false
			}

			if !textOpen {
				if sse.WriteEvent("content_block_start", anthropic.ContentBlockStartEvent{
					Type:         "content_block_start",
					Index:        blockIndex,
					ContentBlock: anthropic.ResponseBlock{Type: "text", Text: ""},
				}) != nil {
					writeFailed = true
					return false
				}
				textOpen = true
			}
			if sse.WriteEvent("content_block_delta", anthropic.ContentBlockDeltaEvent{
				Type:  "content_block_delta",
				Index: blockIndex,
				Delta: anthropic.Delta{Type: "text_delta", Text: parsed.Text},
			}) != nil {
				writeFailed = true
				return false
			}
		}

		return true
	}); err != nil {
		slog.Error("anthropic stream read error", "err", err)
	}

	if writeFailed {
		return
	}

	// Close any open blocks
	if thinkingOpen {
		sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
			Type: "content_block_stop", Index: blockIndex,
		})
		blockIndex++
	}
	if textOpen {
		sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
			Type: "content_block_stop", Index: blockIndex,
		})
	}

	// message_delta + message_stop
	endTurn := "end_turn"
	sse.WriteEvent("message_delta", anthropic.MessageDeltaEvent{
		Type:  "message_delta",
		Delta: anthropic.MessageDeltaData{StopReason: &endTurn},
		Usage: &anthropic.MessageDeltaUsage{OutputTokens: 0},
	})
	sse.WriteEvent("message_stop", anthropic.MessageStopEvent{Type: "message_stop"})
}

// --- Non-agent non-streaming ---

func (s *Server) anthropicNonStreamResponse(w http.ResponseWriter, body io.Reader, model string, msgID string) {
	var thinkingText string
	var contentText string

	readAllFrames(body, func(f protocol.Frame) bool {
		if f.IsJSONFrame() {
			if errMsg := protocol.ExtractJSONError(f); errMsg != "" {
				slog.Error("cursor API error in anthropic non-stream", "msg", errMsg)
			}
			return true
		}

		data, derr := protocol.DecompressFrame(f)
		if derr != nil {
			return true
		}

		parsed := protocol.ParseResponse(data)
		thinkingText += parsed.Thinking
		contentText += parsed.Text
		return true
	})

	content := make([]anthropic.ResponseBlock, 0)
	if thinkingText != "" {
		content = append(content, anthropic.ResponseBlock{Type: "thinking", Thinking: thinkingText})
	}
	if contentText != "" {
		content = append(content, anthropic.ResponseBlock{Type: "text", Text: contentText})
	}

	endTurn := "end_turn"
	writeJSON(w, http.StatusOK, anthropic.MessagesResponse{
		ID:         msgID,
		Type:       "message",
		Role:       "assistant",
		Content:    content,
		Model:      model,
		StopReason: &endTurn,
		Usage:      anthropic.Usage{InputTokens: 0, OutputTokens: 0},
	})
}

// --- Agent mode ---

type toolResult struct {
	ToolUseID string
	Content   string
}

func (s *Server) handleAnthropicAgent(w http.ResponseWriter, r *http.Request, req anthropic.MessagesRequest, authToken string) {
	slog.Info("anthropic agent mode", "stream", req.Stream, "model", req.Model)

	// Check for tool_result blocks in messages → follow-up
	var toolResults []toolResult
	for _, m := range req.Messages {
		if m.Content.Blocks == nil {
			continue
		}
		for _, b := range m.Content.Blocks {
			if b.Type == "tool_result" && b.ToolUseID != "" {
				toolResults = append(toolResults, toolResult{
					ToolUseID: b.ToolUseID,
					Content:   b.Content,
				})
			}
		}
	}

	if len(toolResults) > 0 {
		s.handleAnthropicAgentFollowUp(w, r, req, authToken, toolResults)
		return
	}

	s.handleAnthropicAgentNew(w, r, req, authToken)
}

func (s *Server) handleAnthropicAgentNew(w http.ResponseWriter, r *http.Request, req anthropic.MessagesRequest, authToken string) {
	messages := convertAnthropicToSimple(req)

	body, compressed, err := protocol.BuildChatRequest(messages, req.Model, true, protocol.DefaultAgentTools)
	if err != nil {
		slog.Error("build anthropic agent request failed", "err", err)
		writeAnthropicError(w, http.StatusInternalServerError, "api_error", "Failed to build request")
		return
	}

	var extra map[string]string
	if compressed {
		extra = map[string]string{"connect-content-encoding": "gzip"}
	}

	bidi, err := s.chatClient.OpenBidiStream(r.Context(), authToken, body, extra)
	if err != nil {
		slog.Error("bidi stream failed (anthropic)", "err", err)
		writeAnthropicError(w, http.StatusBadGateway, "api_error", "Failed to connect to Cursor API")
		return
	}

	resp := bidi.Response()
	if resp.StatusCode != 200 {
		errBody, _ := io.ReadAll(resp.Body)
		bidi.Close()
		writeAnthropicError(w, resp.StatusCode, "api_error", fmt.Sprintf("%s: %s", resp.Status, string(errBody)))
		return
	}

	sessionID := uuid.New().String()
	msgID := "msg_" + sessionID
	session := &BidiSession{
		ID:           sessionID,
		Stream:       bidi,
		FrameReader:  NewFrameReader(resp.Body),
		PendingTools: make(map[string]int32),
		Created:      time.Now(),
		LastAccess:   time.Now(),
	}

	if req.Stream {
		s.anthropicStreamAgentResponse(w, session, msgID, req.Model)
	} else {
		s.anthropicNonStreamAgentResponse(w, session, msgID, req.Model)
	}
}

func (s *Server) handleAnthropicAgentFollowUp(w http.ResponseWriter, r *http.Request, req anthropic.MessagesRequest, authToken string, toolResults []toolResult) {
	// Find session by tool_use_id
	var session *BidiSession
	for _, tr := range toolResults {
		session = s.sessions.FindByToolCallID(tr.ToolUseID)
		if session != nil {
			break
		}
	}

	if session == nil {
		slog.Warn("no active bidi session for anthropic tool results, starting new conversation")
		s.handleAnthropicAgentNew(w, r, req, authToken)
		return
	}

	// Send each tool result to Cursor
	session.mu.Lock()
	for _, tr := range toolResults {
		toolEnum, ok := session.PendingTools[tr.ToolUseID]
		if !ok {
			toolEnum = int32(pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE)
		}

		frame := protocol.EncodeToolResultFrame(toolEnum, tr.ToolUseID, tr.Content)
		if err := session.Stream.WriteFrame(frame); err != nil {
			session.mu.Unlock()
			slog.Error("write tool result failed (anthropic)", "err", err)
			s.sessions.Remove(session.ID)
			writeAnthropicError(w, http.StatusBadGateway, "api_error", "Failed to send tool result")
			return
		}
		slog.Info("sent tool result (anthropic)", "tool_use_id", tr.ToolUseID, "tool", toolEnum)
		delete(session.PendingTools, tr.ToolUseID)
	}
	session.mu.Unlock()

	msgID := "msg_" + session.ID

	if req.Stream {
		s.anthropicStreamAgentResponse(w, session, msgID, req.Model)
	} else {
		s.anthropicNonStreamAgentResponse(w, session, msgID, req.Model)
	}
}

// --- Agent streaming response ---

func (s *Server) anthropicStreamAgentResponse(w http.ResponseWriter, session *BidiSession, msgID string, model string) {
	sse := NewAnthropicSSEWriter(w)

	// message_start
	if sse.WriteEvent("message_start", anthropic.MessageStartEvent{
		Type: "message_start",
		Message: anthropic.MessageStartPayload{
			ID:      msgID,
			Type:    "message",
			Role:    "assistant",
			Content: []anthropic.ResponseBlock{},
			Model:   model,
			Usage:   anthropic.Usage{InputTokens: 0, OutputTokens: 0},
		},
	}) != nil {
		session.Close()
		return
	}
	sse.WriteEvent("ping", anthropic.PingEvent{Type: "ping"})

	blockIndex := 0
	thinkingOpen := false
	textOpen := false
	hasToolCalls := false
	writeFailed := false
	seenToolCalls := make(map[string]bool)
	var fullText string

	readTimeout := initialReadTimeout

	for {
		f, err := session.FrameReader.ReadFrame(readTimeout)
		if err == io.EOF {
			break
		}
		if err == ErrReadTimeout {
			if hasToolCalls {
				break
			}
			break
		}
		if err != nil {
			slog.Error("bidi read error (anthropic stream)", "err", err)
			break
		}

		if f.IsJSONFrame() {
			if errMsg := protocol.ExtractJSONError(f); errMsg != "" {
				slog.Error("cursor API error", "msg", errMsg)
			}
			continue
		}

		data, derr := protocol.DecompressFrame(f)
		if derr != nil {
			continue
		}

		parsed := protocol.ParseResponse(data)

		// Thinking → native thinking block
		if parsed.Thinking != "" {
			if !thinkingOpen {
				if sse.WriteEvent("content_block_start", anthropic.ContentBlockStartEvent{
					Type:         "content_block_start",
					Index:        blockIndex,
					ContentBlock: anthropic.ResponseBlock{Type: "thinking", Thinking: ""},
				}) != nil {
					writeFailed = true
					break
				}
				thinkingOpen = true
			}
			if sse.WriteEvent("content_block_delta", anthropic.ContentBlockDeltaEvent{
				Type:  "content_block_delta",
				Index: blockIndex,
				Delta: anthropic.Delta{Type: "thinking_delta", Thinking: parsed.Thinking},
			}) != nil {
				writeFailed = true
				break
			}
		}

		// Text → text block
		if parsed.Text != "" {
			fullText += parsed.Text
			if thinkingOpen {
				sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
					Type: "content_block_stop", Index: blockIndex,
				})
				blockIndex++
				thinkingOpen = false
			}

			if !textOpen {
				if sse.WriteEvent("content_block_start", anthropic.ContentBlockStartEvent{
					Type:         "content_block_start",
					Index:        blockIndex,
					ContentBlock: anthropic.ResponseBlock{Type: "text", Text: ""},
				}) != nil {
					writeFailed = true
					break
				}
				textOpen = true
			}
			if sse.WriteEvent("content_block_delta", anthropic.ContentBlockDeltaEvent{
				Type:  "content_block_delta",
				Index: blockIndex,
				Delta: anthropic.Delta{Type: "text_delta", Text: parsed.Text},
			}) != nil {
				writeFailed = true
				break
			}
		}

		// Tool calls → tool_use blocks
		for _, tc := range parsed.ToolCalls {
			if seenToolCalls[tc.ToolCallID] {
				continue
			}
			seenToolCalls[tc.ToolCallID] = true
			hasToolCalls = true

			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			// Close any open blocks before tool_use
			if thinkingOpen {
				sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
					Type: "content_block_stop", Index: blockIndex,
				})
				blockIndex++
				thinkingOpen = false
			}
			if textOpen {
				sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
					Type: "content_block_stop", Index: blockIndex,
				})
				blockIndex++
				textOpen = false
			}

			toolName := resolveToolName(tc)

			sse.WriteEvent("content_block_start", anthropic.ContentBlockStartEvent{
				Type:  "content_block_start",
				Index: blockIndex,
				ContentBlock: anthropic.ResponseBlock{
					Type:  "tool_use",
					ID:    tc.ToolCallID,
					Name:  toolName,
					Input: json.RawMessage("{}"),
				},
			})
			// Full args via input_json_delta (SDK accumulates from deltas only)
			if tc.RawArgs != "" {
				sse.WriteEvent("content_block_delta", anthropic.ContentBlockDeltaEvent{
					Type:  "content_block_delta",
					Index: blockIndex,
					Delta: anthropic.Delta{Type: "input_json_delta", PartialJSON: tc.RawArgs},
				})
			}
			sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
				Type: "content_block_stop", Index: blockIndex,
			})
			blockIndex++

			readTimeout = toolCallReadTimeout
		}
	}

	if writeFailed {
		session.Close()
		return
	}

	// Text-based tool call fallback
	if !hasToolCalls && fullText != "" {
		for _, tc := range protocol.ParseToolCallsFromText(fullText) {
			hasToolCalls = true

			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			if textOpen {
				sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
					Type: "content_block_stop", Index: blockIndex,
				})
				blockIndex++
				textOpen = false
			}

			toolName := resolveToolName(tc)

			sse.WriteEvent("content_block_start", anthropic.ContentBlockStartEvent{
				Type:  "content_block_start",
				Index: blockIndex,
				ContentBlock: anthropic.ResponseBlock{
					Type:  "tool_use",
					ID:    tc.ToolCallID,
					Name:  toolName,
					Input: json.RawMessage("{}"),
				},
			})
			if tc.RawArgs != "" {
				sse.WriteEvent("content_block_delta", anthropic.ContentBlockDeltaEvent{
					Type:  "content_block_delta",
					Index: blockIndex,
					Delta: anthropic.Delta{Type: "input_json_delta", PartialJSON: tc.RawArgs},
				})
			}
			sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
				Type: "content_block_stop", Index: blockIndex,
			})
			blockIndex++
		}
	}

	// Close remaining open blocks
	if thinkingOpen {
		sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
			Type: "content_block_stop", Index: blockIndex,
		})
		blockIndex++
	}
	if textOpen {
		sse.WriteEvent("content_block_stop", anthropic.ContentBlockStopEvent{
			Type: "content_block_stop", Index: blockIndex,
		})
	}

	stopReason := "end_turn"
	if hasToolCalls {
		stopReason = "tool_use"
		s.sessions.Store(session)
	} else {
		session.Close()
	}

	sse.WriteEvent("message_delta", anthropic.MessageDeltaEvent{
		Type:  "message_delta",
		Delta: anthropic.MessageDeltaData{StopReason: &stopReason},
		Usage: &anthropic.MessageDeltaUsage{OutputTokens: 0},
	})
	sse.WriteEvent("message_stop", anthropic.MessageStopEvent{Type: "message_stop"})
}

// --- Agent non-streaming response ---

func (s *Server) anthropicNonStreamAgentResponse(w http.ResponseWriter, session *BidiSession, msgID string, model string) {
	var thinkingText string
	var contentText string
	var toolUseBlocks []anthropic.ResponseBlock
	seenToolCalls := make(map[string]bool)

	readTimeout := initialReadTimeout

	for {
		f, err := session.FrameReader.ReadFrame(readTimeout)
		if err == io.EOF {
			break
		}
		if err == ErrReadTimeout {
			if len(toolUseBlocks) > 0 {
				break
			}
			break
		}
		if err != nil {
			slog.Error("bidi read error (anthropic non-stream)", "err", err)
			break
		}

		if f.IsJSONFrame() {
			if errMsg := protocol.ExtractJSONError(f); errMsg != "" {
				slog.Error("cursor API error", "msg", errMsg)
			}
			continue
		}

		data, derr := protocol.DecompressFrame(f)
		if derr != nil {
			continue
		}

		parsed := protocol.ParseResponse(data)
		thinkingText += parsed.Thinking
		contentText += parsed.Text

		for _, tc := range parsed.ToolCalls {
			if seenToolCalls[tc.ToolCallID] {
				continue
			}
			seenToolCalls[tc.ToolCallID] = true

			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			inputJSON := json.RawMessage(tc.RawArgs)
			if tc.RawArgs == "" {
				inputJSON = json.RawMessage("{}")
			}

			toolUseBlocks = append(toolUseBlocks, anthropic.ResponseBlock{
				Type:  "tool_use",
				ID:    tc.ToolCallID,
				Name:  resolveToolName(tc),
				Input: inputJSON,
			})
			readTimeout = toolCallReadTimeout
		}
	}

	// Text-based tool call fallback
	if len(toolUseBlocks) == 0 && contentText != "" {
		for _, tc := range protocol.ParseToolCallsFromText(contentText) {
			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			inputJSON := json.RawMessage(tc.RawArgs)
			if tc.RawArgs == "" {
				inputJSON = json.RawMessage("{}")
			}

			toolUseBlocks = append(toolUseBlocks, anthropic.ResponseBlock{
				Type:  "tool_use",
				ID:    tc.ToolCallID,
				Name:  resolveToolName(tc),
				Input: inputJSON,
			})
		}
	}

	content := make([]anthropic.ResponseBlock, 0)
	if thinkingText != "" {
		content = append(content, anthropic.ResponseBlock{Type: "thinking", Thinking: thinkingText})
	}
	if contentText != "" {
		content = append(content, anthropic.ResponseBlock{Type: "text", Text: contentText})
	}
	content = append(content, toolUseBlocks...)

	stopReason := "end_turn"
	if len(toolUseBlocks) > 0 {
		stopReason = "tool_use"
		s.sessions.Store(session)
	} else {
		session.Close()
	}

	writeJSON(w, http.StatusOK, anthropic.MessagesResponse{
		ID:         msgID,
		Type:       "message",
		Role:       "assistant",
		Content:    content,
		Model:      model,
		StopReason: &stopReason,
		Usage:      anthropic.Usage{InputTokens: 0, OutputTokens: 0},
	})
}

// writeAnthropicError sends an Anthropic-format error response.
func writeAnthropicError(w http.ResponseWriter, status int, errType string, message string) {
	writeJSON(w, status, anthropic.ErrorResponse{
		Type: "error",
		Error: anthropic.ErrorBody{
			Type:    errType,
			Message: message,
		},
	})
}
