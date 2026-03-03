package protocol

import (
	"runtime"
	"time"

	pb "cursor2api/gen/cursorpb"
	"cursor2api/internal/config"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// BuildChatRequest constructs and encodes a StreamUnifiedChatWithToolsRequest.
// Returns the ConnectRPC-framed body and whether gzip compression was applied.
func BuildChatRequest(messages []SimpleMessage, modelName string, agentMode bool, tools []pb.ClientSideToolV2) ([]byte, bool, error) {
	var instruction string
	var chatMessages []*pb.StreamUnifiedChatWithToolsRequest_Request_Message
	var msgIDs []*pb.StreamUnifiedChatWithToolsRequest_Request_MessageId

	chatModeEnum := config.ChatModeAsk
	if agentMode {
		chatModeEnum = config.ChatModeAgent
	}

	for _, m := range messages {
		if m.Role == "system" {
			if instruction != "" {
				instruction += "\n"
			}
			instruction += m.Content
			continue
		}

		role := config.RoleUser
		if m.Role == "assistant" {
			role = config.RoleAssistant
		}
		msgID := uuid.New().String()

		msg := &pb.StreamUnifiedChatWithToolsRequest_Request_Message{
			Content:   m.Content,
			Role:      role,
			MessageId: msgID,
		}
		if m.Role == "user" {
			msg.ChatModeEnum = chatModeEnum
		}

		chatMessages = append(chatMessages, msg)
		msgIDs = append(msgIDs, &pb.StreamUnifiedChatWithToolsRequest_Request_MessageId{
			Role:      role,
			MessageId: msgID,
		})
	}

	req := &pb.StreamUnifiedChatWithToolsRequest{
		Request: &pb.StreamUnifiedChatWithToolsRequest_Request{
			Messages: chatMessages,
			Unknown2: 1,
			Instruction: &pb.StreamUnifiedChatWithToolsRequest_Request_Instruction{
				Instruction: instruction,
			},
			Unknown4: 1,
			Model: &pb.StreamUnifiedChatWithToolsRequest_Request_Model{
				Name: modelName,
			},
			Unknown13: 1,
			CursorSetting: &pb.StreamUnifiedChatWithToolsRequest_Request_CursorSetting{
				Name:     `cursor\aisettings`,
				Unknown8: 1,
				Unknown9: 1,
			},
			Unknown19:      1,
			ConversationId: uuid.New().String(),
			Metadata: &pb.StreamUnifiedChatWithToolsRequest_Request_Metadata{
				Os:        runtime.GOOS,
				Arch:      runtime.GOARCH,
				Version:   osVersion(),
				Path:      execPath(),
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
			},
			MessageIds: msgIDs,
		},
	}

	if agentMode {
		req.Request.IsAgentic = true
		req.Request.SupportedTools = tools
	}

	data, err := proto.Marshal(req)
	if err != nil {
		return nil, false, err
	}

	// Gzip if >= 3 non-system messages (matching Node.js behavior)
	compress := len(chatMessages) >= 3
	if compress {
		gz, err := Gzip(data)
		if err != nil {
			return nil, false, err
		}
		return EncodeFrame(gz, true), true, nil
	}

	return EncodeFrame(data, false), false, nil
}

// SimpleMessage is the minimal message for request building.
type SimpleMessage struct {
	Role    string
	Content string
}

func execPath() string {
	return "/usr/bin/cursor"
}

// osVersion returns a spoofed version string matching what the Cursor desktop
// client sends. These are intentionally hardcoded to mimic the real client
// fingerprint rather than reflect the actual host OS version.
func osVersion() string {
	switch runtime.GOOS {
	case "windows":
		return "10.0.22631"
	case "darwin":
		return "24.0.0"
	default:
		return "6.1.0"
	}
}
