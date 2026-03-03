package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"cursor2api/internal/openai"
	"cursor2api/internal/protocol"

	"github.com/google/uuid"
)

const (
	// After the first tool call, wait this long for additional tool calls
	// before assuming the server is waiting for results.
	toolCallReadTimeout = 3 * time.Second
	// Maximum time to wait for the first response frame.
	initialReadTimeout = 60 * time.Second
)

func (s *Server) handleAgentChat(w http.ResponseWriter, r *http.Request, req openai.ChatCompletionRequest, authToken string) {
	slog.Info("agent mode", "stream", req.Stream, "model", req.Model)

	// Detect follow-up requests containing tool results
	var toolResultMsgs []openai.Message
	for _, m := range req.Messages {
		if m.Role == "tool" {
			toolResultMsgs = append(toolResultMsgs, m)
		}
	}

	if len(toolResultMsgs) > 0 {
		s.handleAgentFollowUp(w, r, req, authToken, toolResultMsgs)
		return
	}

	s.handleAgentNew(w, r, req, authToken)
}

// handleAgentNew opens a new bidi stream to Cursor and reads until we get
// tool calls (session stored for follow-up) or the stream ends.
func (s *Server) handleAgentNew(w http.ResponseWriter, r *http.Request, req openai.ChatCompletionRequest, authToken string) {
	messages := convertMessages(req.Messages)

	body, compressed, err := protocol.BuildChatRequest(messages, req.Model, true, protocol.DefaultAgentTools)
	if err != nil {
		slog.Error("build agent request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to build request"})
		return
	}

	var extra map[string]string
	if compressed {
		extra = map[string]string{"connect-content-encoding": "gzip"}
	}

	bidi, err := s.chatClient.OpenBidiStream(r.Context(), authToken, body, extra)
	if err != nil {
		slog.Error("bidi stream failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Failed to connect to Cursor API"})
		return
	}

	resp := bidi.Response()
	if resp.StatusCode != 200 {
		errBody, _ := io.ReadAll(resp.Body)
		bidi.Close()
		writeJSON(w, resp.StatusCode, map[string]string{"error": resp.Status, "details": string(errBody)})
		return
	}

	sessionID := uuid.New().String()
	responseID := "chatcmpl-" + sessionID
	session := &BidiSession{
		ID:           sessionID,
		Stream:       bidi,
		FrameReader:  NewFrameReader(resp.Body),
		PendingTools: make(map[string]int32),
		Created:      time.Now(),
		LastAccess:   time.Now(),
	}

	if req.Stream {
		s.streamAgentResponse(w, session, responseID, req.Model)
	} else {
		s.nonStreamAgentResponse(w, session, responseID, req.Model)
	}
}

// handleAgentFollowUp finds the active bidi session, sends tool results,
// and continues reading the response.
func (s *Server) handleAgentFollowUp(w http.ResponseWriter, r *http.Request, req openai.ChatCompletionRequest, authToken string, toolResults []openai.Message) {
	// Find session by tool_call_id
	var session *BidiSession
	for _, m := range toolResults {
		if m.ToolCallID != "" {
			session = s.sessions.FindByToolCallID(m.ToolCallID)
			break
		}
	}

	if session == nil {
		slog.Warn("no active bidi session for tool results, starting new conversation")
		s.handleAgentNew(w, r, req, authToken)
		return
	}

	// Send each tool result to Cursor
	session.mu.Lock()
	for _, m := range toolResults {
		toolEnum, ok := session.PendingTools[m.ToolCallID]
		if !ok {
			toolEnum = 5 // default to READ_FILE
		}

		frame := protocol.EncodeToolResultFrame(toolEnum, m.ToolCallID, m.Content)
		if err := session.Stream.WriteFrame(frame); err != nil {
			session.mu.Unlock()
			slog.Error("write tool result failed", "err", err)
			s.sessions.Remove(session.ID)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Failed to send tool result"})
			return
		}
		slog.Info("sent tool result", "tool_call_id", m.ToolCallID, "tool", toolEnum, "content_len", len(m.Content))
		delete(session.PendingTools, m.ToolCallID)
	}
	session.mu.Unlock()

	responseID := "chatcmpl-" + session.ID

	if req.Stream {
		s.streamAgentResponse(w, session, responseID, req.Model)
	} else {
		s.nonStreamAgentResponse(w, session, responseID, req.Model)
	}
}

// convertMessages translates OpenAI messages to protocol messages.
// Tool-role messages are converted to user messages for Cursor compatibility.
func convertMessages(msgs []openai.Message) []protocol.SimpleMessage {
	result := make([]protocol.SimpleMessage, 0, len(msgs))
	for _, m := range msgs {
		sm := protocol.SimpleMessage{
			Role:    m.Role,
			Content: m.Content,
		}
		if m.Role == "tool" {
			sm.Role = "user"
		}
		result = append(result, sm)
	}
	return result
}

func (s *Server) streamAgentResponse(w http.ResponseWriter, session *BidiSession, responseID string, model string) {
	sse := NewSSEWriter(w)
	tw := &thinkingWrapper{}

	seenToolCalls := make(map[string]bool)
	hasToolCalls := false
	toolCallIndex := 0
	var fullText string

	readTimeout := initialReadTimeout

	for {
		f, err := session.FrameReader.ReadFrame(readTimeout)
		if err == io.EOF {
			break
		}
		if err == ErrReadTimeout {
			if hasToolCalls {
				// Server is waiting for tool results — return to client
				break
			}
			// No tool calls and no data — stream ended or stalled
			break
		}
		if err != nil {
			slog.Error("bidi read error", "err", err)
			sse.WriteError("Stream processing error")
			break
		}

		if f.IsJSONFrame() {
			if errMsg := protocol.ExtractJSONError(f); errMsg != "" {
				sse.WriteError(errMsg)
			}
			continue
		}

		data, derr := protocol.DecompressFrame(f)
		if derr != nil {
			continue
		}

		parsed := protocol.ParseResponse(data)

		// Emit tool calls in OpenAI format
		for _, tc := range parsed.ToolCalls {
			if seenToolCalls[tc.ToolCallID] {
				continue
			}
			seenToolCalls[tc.ToolCallID] = true
			hasToolCalls = true

			// Track for result encoding
			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()

			// Register for session lookup
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			sse.WriteEvent(openai.ChatCompletionChunk{
				ID:      responseID,
				Object:  "chat.completion.chunk",
				Created: time.Now().Unix(),
				Model:   model,
				Choices: []openai.Choice{{
					Index: 0,
					Delta: &openai.Delta{
						ToolCalls: []openai.ToolCallItem{{
							Index: toolCallIndex,
							ID:    tc.ToolCallID,
							Type:  "function",
							Function: openai.ToolCallFunction{
								Name:      resolveToolName(tc),
								Arguments: tc.RawArgs,
							},
						}},
					},
				}},
			})
			toolCallIndex++

			// After first tool call, use shorter timeout for collecting remaining tool calls
			readTimeout = toolCallReadTimeout
		}

		// Emit text content
		if parsed.Text != "" {
			fullText += parsed.Text
		}
		content := tw.Wrap(parsed.Thinking, parsed.Text)
		if content != "" {
			sse.WriteEvent(openai.ChatCompletionChunk{
				ID:      responseID,
				Object:  "chat.completion.chunk",
				Created: time.Now().Unix(),
				Model:   model,
				Choices: []openai.Choice{{
					Index: 0,
					Delta: &openai.Delta{Content: content},
				}},
			})
		}
	}

	// Text-based tool call fallback (for models that embed tool calls in text)
	if !hasToolCalls && fullText != "" {
		for _, tc := range protocol.ParseToolCallsFromText(fullText) {
			hasToolCalls = true

			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			sse.WriteEvent(openai.ChatCompletionChunk{
				ID:      responseID,
				Object:  "chat.completion.chunk",
				Created: time.Now().Unix(),
				Model:   model,
				Choices: []openai.Choice{{
					Index: 0,
					Delta: &openai.Delta{
						ToolCalls: []openai.ToolCallItem{{
							Index: toolCallIndex,
							ID:    tc.ToolCallID,
							Type:  "function",
							Function: openai.ToolCallFunction{
								Name:      resolveToolName(tc),
								Arguments: tc.RawArgs,
							},
						}},
					},
				}},
			})
			toolCallIndex++
		}
	}

	finishReason := "stop"
	if hasToolCalls {
		finishReason = "tool_calls"
		// Store session for follow-up requests
		s.sessions.Store(session)
	} else {
		// No tool calls — clean up
		session.Close()
	}

	sse.WriteEvent(openai.ChatCompletionChunk{
		ID:      responseID,
		Object:  "chat.completion.chunk",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []openai.Choice{{
			Index:        0,
			Delta:        &openai.Delta{},
			FinishReason: &finishReason,
		}},
	})
	sse.WriteDone()
}

func (s *Server) nonStreamAgentResponse(w http.ResponseWriter, session *BidiSession, responseID string, model string) {
	tw := &thinkingWrapper{}
	var content string
	var toolCalls []openai.ToolCallItem
	seenToolCalls := make(map[string]bool)
	toolCallIndex := 0

	readTimeout := initialReadTimeout

	for {
		f, err := session.FrameReader.ReadFrame(readTimeout)
		if err == io.EOF {
			break
		}
		if err == ErrReadTimeout {
			if len(toolCalls) > 0 {
				break
			}
			break
		}
		if err != nil {
			slog.Error("bidi read error (non-stream)", "err", err)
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

		for _, tc := range parsed.ToolCalls {
			if seenToolCalls[tc.ToolCallID] {
				continue
			}
			seenToolCalls[tc.ToolCallID] = true

			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			toolCalls = append(toolCalls, openai.ToolCallItem{
				Index: toolCallIndex,
				ID:    tc.ToolCallID,
				Type:  "function",
				Function: openai.ToolCallFunction{
					Name:      resolveToolName(tc),
					Arguments: tc.RawArgs,
				},
			})
			toolCallIndex++
			readTimeout = toolCallReadTimeout
		}

		content += tw.Wrap(parsed.Thinking, parsed.Text)
	}

	// Text-based tool call fallback
	if len(toolCalls) == 0 && content != "" {
		for _, tc := range protocol.ParseToolCallsFromText(content) {
			session.mu.Lock()
			session.PendingTools[tc.ToolCallID] = tc.Tool
			session.mu.Unlock()
			s.sessions.RegisterToolCall(tc.ToolCallID, session.ID)

			toolCalls = append(toolCalls, openai.ToolCallItem{
				Index: toolCallIndex,
				ID:    tc.ToolCallID,
				Type:  "function",
				Function: openai.ToolCallFunction{
					Name:      resolveToolName(tc),
					Arguments: tc.RawArgs,
				},
			})
			toolCallIndex++
		}
	}

	finishReason := "stop"
	if len(toolCalls) > 0 {
		finishReason = "tool_calls"
		s.sessions.Store(session)
	} else {
		session.Close()
	}

	var contentPtr *string
	if content != "" {
		contentPtr = &content
	}

	msg := &openai.ResponseMessage{
		Role:    "assistant",
		Content: contentPtr,
	}
	if len(toolCalls) > 0 {
		msg.ToolCalls = toolCalls
	}

	writeJSON(w, http.StatusOK, openai.ChatCompletionResponse{
		ID:      responseID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []openai.Choice{{
			Index:        0,
			Message:      msg,
			FinishReason: &finishReason,
		}},
	})
}

func resolveToolName(tc protocol.ToolCall) string {
	if tc.Name != "" {
		return tc.Name
	}
	if name, ok := protocol.ToolToName[tc.Tool]; ok {
		return name
	}
	return fmt.Sprintf("tool_%d", tc.Tool)
}
