package server

import (
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"

	"cursor2api/internal/cursor"
	"cursor2api/internal/protocol"
)

const (
	sessionInactivityTimeout = 5 * time.Minute
	sessionMaxLifetime       = 30 * time.Minute
	sessionCleanupInterval   = 1 * time.Minute
)

// BidiSession tracks an active bidirectional stream to Cursor.
type BidiSession struct {
	ID           string
	Stream       *cursor.BidiStream
	FrameReader  *FrameReader
	PendingTools map[string]int32 // tool_call_id → tool enum
	Created      time.Time
	LastAccess   time.Time
	mu           sync.Mutex
}

// Close shuts down the session's stream and reader.
func (s *BidiSession) Close() {
	if s.FrameReader != nil {
		s.FrameReader.Close()
	}
	if s.Stream != nil {
		s.Stream.Close()
	}
}

// SessionManager tracks active bidi sessions and maps tool_call_ids to sessions.
type SessionManager struct {
	sessions    map[string]*BidiSession // session ID → session
	toolCallMap map[string]string       // tool_call_id → session ID
	mu          sync.RWMutex
	done        chan struct{}
}

// NewSessionManager creates a SessionManager and starts background cleanup.
func NewSessionManager() *SessionManager {
	sm := &SessionManager{
		sessions:    make(map[string]*BidiSession),
		toolCallMap: make(map[string]string),
		done:        make(chan struct{}),
	}
	go sm.cleanupLoop()
	return sm
}

// Store saves a session for later retrieval.
func (sm *SessionManager) Store(session *BidiSession) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.sessions[session.ID] = session
}

// RegisterToolCall maps a tool_call_id to a session ID for follow-up lookup.
func (sm *SessionManager) RegisterToolCall(toolCallID string, sessionID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.toolCallMap[toolCallID] = sessionID
}

// FindByToolCallID returns the session associated with a tool_call_id, or nil.
func (sm *SessionManager) FindByToolCallID(toolCallID string) *BidiSession {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	sid, ok := sm.toolCallMap[toolCallID]
	if !ok {
		return nil
	}
	session, ok := sm.sessions[sid]
	if !ok {
		return nil
	}
	session.LastAccess = time.Now()
	return session
}

// Remove closes and removes a session and its tool call mappings.
func (sm *SessionManager) Remove(sessionID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	session, ok := sm.sessions[sessionID]
	if ok {
		session.Close()
		delete(sm.sessions, sessionID)
	}
	for tcID, sID := range sm.toolCallMap {
		if sID == sessionID {
			delete(sm.toolCallMap, tcID)
		}
	}
}

// Close stops the cleanup goroutine and closes all sessions.
func (sm *SessionManager) Close() {
	close(sm.done)
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for _, s := range sm.sessions {
		s.Close()
	}
}

func (sm *SessionManager) cleanupLoop() {
	ticker := time.NewTicker(sessionCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			sm.cleanup()
		case <-sm.done:
			return
		}
	}
}

func (sm *SessionManager) cleanup() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	now := time.Now()
	for id, s := range sm.sessions {
		if now.Sub(s.Created) > sessionMaxLifetime || now.Sub(s.LastAccess) > sessionInactivityTimeout {
			slog.Info("cleaning up stale bidi session", "id", id, "age", now.Sub(s.Created).String())
			s.Close()
			delete(sm.sessions, id)
			for tcID, sID := range sm.toolCallMap {
				if sID == id {
					delete(sm.toolCallMap, tcID)
				}
			}
		}
	}
}

// FrameReader reads ConnectRPC frames from a response body in a background
// goroutine. Frames are available via ReadFrame with timeout support.
type FrameReader struct {
	frameCh chan protocol.Frame
	errCh   chan error
	done    chan struct{}
}

// NewFrameReader starts reading frames from body in the background.
func NewFrameReader(body io.Reader) *FrameReader {
	fr := &FrameReader{
		frameCh: make(chan protocol.Frame, 32),
		errCh:   make(chan error, 1),
		done:    make(chan struct{}),
	}
	go fr.readLoop(body)
	return fr
}

func (fr *FrameReader) readLoop(body io.Reader) {
	defer close(fr.frameCh)
	err := readAllFrames(body, func(f protocol.Frame) bool {
		select {
		case fr.frameCh <- f:
			return true
		case <-fr.done:
			return false
		}
	})
	if err != nil {
		select {
		case fr.errCh <- err:
		default:
		}
	}
}

// ErrReadTimeout is returned when ReadFrame times out waiting for data.
var ErrReadTimeout = errors.New("read timeout")

// ReadFrame returns the next frame from the stream.
// Returns (frame, nil) on success, (_, io.EOF) on stream end,
// or (_, ErrReadTimeout) if no data arrives within timeout.
func (fr *FrameReader) ReadFrame(timeout time.Duration) (protocol.Frame, error) {
	select {
	case f, ok := <-fr.frameCh:
		if !ok {
			return f, io.EOF
		}
		return f, nil
	case err := <-fr.errCh:
		return protocol.Frame{}, err
	case <-time.After(timeout):
		return protocol.Frame{}, ErrReadTimeout
	}
}

// Close stops the background reader goroutine.
func (fr *FrameReader) Close() {
	select {
	case <-fr.done:
	default:
		close(fr.done)
	}
}
