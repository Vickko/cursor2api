// Command biditest: debug tool for testing bidi agent mode with Cursor API.
// Usage: go run ./cmd/biditest
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"cursor2api/internal/cursor"
	"cursor2api/internal/protocol"

	pb "cursor2api/gen/cursorpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))

	token := os.Getenv("CURSOR_TOKEN")
	if token == "" {
		st, err := cursor.ReadTokenFromStorage()
		if err != nil || st == nil {
			fmt.Fprintln(os.Stderr, "CURSOR_TOKEN not set and local token unavailable")
			os.Exit(1)
		}
		token = st.FormatToken()
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	messages := []protocol.SimpleMessage{
		{Role: "user", Content: "Use the read_file tool to read /etc/hostname. You MUST call the tool, do not answer directly."},
	}

	body, compressed, err := protocol.BuildChatRequest(messages, "cursor-small", true, protocol.DefaultAgentTools)
	if err != nil {
		slog.Error("build request failed", "err", err)
		os.Exit(1)
	}

	var extra map[string]string
	if compressed {
		extra = map[string]string{"connect-content-encoding": "gzip"}
	}

	client := cursor.NewHTTP2Client("")

	fmt.Fprintln(os.Stderr, "=== Opening bidi stream ===")
	bidi, err := cursor.OpenBidiStream(ctx, client, token, body, extra)
	if err != nil {
		slog.Error("bidi failed", "err", err)
		os.Exit(1)
	}
	defer bidi.Close()

	resp := bidi.Response()
	fmt.Fprintf(os.Stderr, "Status: %d\n", resp.StatusCode)

	if resp.StatusCode != 200 {
		buf := make([]byte, 4096)
		n, _ := resp.Body.Read(buf)
		fmt.Fprintf(os.Stderr, "Error body: %s\n", string(buf[:n]))
		return
	}

	frameCount := 0
	readBuf := make([]byte, 64*1024)
	var frameBuf []byte

	for {
		n, err := resp.Body.Read(readBuf)
		if n > 0 {
			frameBuf = append(frameBuf, readBuf[:n]...)
			frames, remaining := protocol.ParseFrames(frameBuf)
			frameBuf = remaining

			for _, f := range frames {
				frameCount++
				fmt.Fprintf(os.Stderr, "\n--- Frame %d (type=%d, payload=%d bytes) ---\n", frameCount, f.Type, len(f.Payload))

				if f.IsJSONFrame() {
					data, _ := protocol.DecompressFrame(f)
					fmt.Fprintf(os.Stderr, "JSON: %s\n", string(data))
					continue
				}

				data, derr := protocol.DecompressFrame(f)
				if derr != nil {
					fmt.Fprintf(os.Stderr, "Decompress error: %v\n", derr)
					continue
				}

				// Parse with protobuf to get known fields
				parsed := protocol.ParseResponse(data)
				fmt.Fprintf(os.Stderr, "  text=%q (len=%d)\n", truncate(parsed.Text, 120), len(parsed.Text))
				fmt.Fprintf(os.Stderr, "  thinking=%q (len=%d)\n", truncate(parsed.Thinking, 80), len(parsed.Thinking))
				fmt.Fprintf(os.Stderr, "  tool_calls=%d\n", len(parsed.ToolCalls))
				for _, tc := range parsed.ToolCalls {
					fmt.Fprintf(os.Stderr, "    tool=%d id=%s name=%s args=%s\n", tc.Tool, tc.ToolCallID, tc.Name, truncate(tc.RawArgs, 100))
				}

				// Inspect raw protobuf field numbers + recursively examine nested messages
				fmt.Fprintf(os.Stderr, "  raw fields: ")
				inspectProtoFields(data)
				fmt.Fprintln(os.Stderr)

				// Dump field 2 contents to see if tool calls are nested
				dumpNestedFields(data, "  ")

				// Try to unmarshal as StreamUnifiedChatWithToolsResponse and check ToolCallV2
				msg := &pb.StreamUnifiedChatWithToolsResponse{}
				if perr := proto.Unmarshal(data, msg); perr == nil {
					if msg.ToolCallV2 != nil {
						fmt.Fprintf(os.Stderr, "  >>> ToolCallV2: tool=%d id=%s name=%s args=%s\n",
							msg.ToolCallV2.Tool, msg.ToolCallV2.ToolCallId, msg.ToolCallV2.Name, msg.ToolCallV2.RawArgs)
					}
					if msg.ToolCall != nil {
						fmt.Fprintf(os.Stderr, "  >>> ToolCallV1: id=%s name=%s args=%s\n",
							msg.ToolCall.ToolCallId, msg.ToolCall.Name, msg.ToolCall.Arguments)
					}
				}
			}
		}

		if err != nil {
			fmt.Fprintf(os.Stderr, "\n=== Stream ended: %v, %d frames total ===\n", err, frameCount)
			break
		}
	}
}

func inspectProtoFields(data []byte) {
	remaining := data
	for len(remaining) > 0 {
		num, wtype, n := protowire.ConsumeTag(remaining)
		if n < 0 {
			break
		}
		remaining = remaining[n:]

		var valLen int
		switch wtype {
		case protowire.VarintType:
			_, valLen = protowire.ConsumeVarint(remaining)
		case protowire.Fixed32Type:
			_, valLen = protowire.ConsumeFixed32(remaining)
		case protowire.Fixed64Type:
			_, valLen = protowire.ConsumeFixed64(remaining)
		case protowire.BytesType:
			v, vn := protowire.ConsumeBytes(remaining)
			valLen = vn
			_ = v
		default:
			return
		}
		if valLen < 0 {
			break
		}

		fmt.Fprintf(os.Stderr, "%d(w%d) ", num, wtype)
		remaining = remaining[valLen:]
	}
}

func dumpNestedFields(data []byte, indent string) {
	remaining := data
	for len(remaining) > 0 {
		num, wtype, n := protowire.ConsumeTag(remaining)
		if n < 0 {
			break
		}
		remaining = remaining[n:]

		switch wtype {
		case protowire.VarintType:
			v, vn := protowire.ConsumeVarint(remaining)
			if vn < 0 {
				return
			}
			fmt.Fprintf(os.Stderr, "%sfield %d (varint): %d\n", indent, num, v)
			remaining = remaining[vn:]
		case protowire.BytesType:
			v, vn := protowire.ConsumeBytes(remaining)
			if vn < 0 {
				return
			}
			// Try to interpret as string
			if isPrintable(v) && len(v) < 200 {
				fmt.Fprintf(os.Stderr, "%sfield %d (bytes/%d): %q\n", indent, num, len(v), string(v))
			} else if len(v) > 5 {
				// Try to parse as nested protobuf
				fmt.Fprintf(os.Stderr, "%sfield %d (bytes/%d): [nested?]\n", indent, num, len(v))
				dumpNestedFields(v, indent+"  ")
			} else {
				fmt.Fprintf(os.Stderr, "%sfield %d (bytes/%d): %x\n", indent, num, len(v), v)
			}
			remaining = remaining[vn:]
		case protowire.Fixed32Type:
			_, vn := protowire.ConsumeFixed32(remaining)
			if vn < 0 {
				return
			}
			remaining = remaining[vn:]
		case protowire.Fixed64Type:
			_, vn := protowire.ConsumeFixed64(remaining)
			if vn < 0 {
				return
			}
			remaining = remaining[vn:]
		default:
			return
		}
	}
}

func isPrintable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return false
		}
	}
	return len(b) > 0
}

func truncate(s string, max int) string {
	if len(s) > max {
		return s[:max] + "..."
	}
	return s
}
