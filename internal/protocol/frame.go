package protocol

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
)

// FrameType indicates the type of a response frame.
type FrameType int

const (
	FrameProto     FrameType = iota // magic 0x00: uncompressed protobuf
	FrameProtoGzip                  // magic 0x01: gzip protobuf
	FrameJSON                       // magic 0x02: uncompressed JSON (error/trailer)
	FrameJSONGzip                   // magic 0x03: gzip JSON (error/trailer)
)

// Frame represents a ConnectRPC frame: [flags:1][length:4BE][payload].
type Frame struct {
	Type    FrameType
	Payload []byte
}

// EncodeFrame wraps payload in a ConnectRPC frame envelope.
func EncodeFrame(payload []byte, compress bool) []byte {
	buf := make([]byte, 5+len(payload))
	if compress {
		buf[0] = 0x01
	}
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(payload)))
	copy(buf[5:], payload)
	return buf
}

// ParseFrames extracts all complete frames from data, returning parsed frames
// and any remaining bytes that form an incomplete frame.
func ParseFrames(data []byte) (frames []Frame, remaining []byte) {
	for len(data) >= 5 {
		magic := data[0]
		length := binary.BigEndian.Uint32(data[1:5])
		if uint32(len(data)-5) < length {
			break
		}
		payload := make([]byte, length)
		copy(payload, data[5:5+length])

		var ft FrameType
		switch magic {
		case 0x00:
			ft = FrameProto
		case 0x01:
			ft = FrameProtoGzip
		case 0x02:
			ft = FrameJSON
		case 0x03:
			ft = FrameJSONGzip
		default:
			ft = FrameProto // best effort
		}

		frames = append(frames, Frame{Type: ft, Payload: payload})
		data = data[5+length:]
	}
	return frames, data
}

// DecompressFrame gunzips the payload if the frame is compressed.
func DecompressFrame(f Frame) ([]byte, error) {
	if f.Type == FrameProtoGzip || f.Type == FrameJSONGzip {
		return Gunzip(f.Payload)
	}
	return f.Payload, nil
}

// IsJSONFrame returns true if the frame contains JSON (error/trailer).
func (f Frame) IsJSONFrame() bool {
	return f.Type == FrameJSON || f.Type == FrameJSONGzip
}

// ExtractJSONError extracts an error message from a JSON error frame.
// Returns empty string if not a JSON error frame or no error found.
func ExtractJSONError(f Frame) string {
	if !f.IsJSONFrame() {
		return ""
	}
	data, err := DecompressFrame(f)
	if err != nil {
		return ""
	}

	var msg struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details []struct {
				Debug struct {
					Error   string `json:"error"`
					Details struct {
						Title  string `json:"title"`
						Detail string `json:"detail"`
					} `json:"details"`
				} `json:"debug"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		slog.Warn("json frame parse failed", "raw", string(data[:min(len(data), 200)]))
		return string(data)
	}

	if len(msg.Error.Details) > 0 {
		d := msg.Error.Details[0].Debug
		if d.Details.Detail != "" {
			return d.Details.Detail
		}
		if d.Error != "" {
			return d.Error
		}
	}
	if msg.Error.Message != "" {
		return msg.Error.Code + ": " + msg.Error.Message
	}
	return ""
}

// Gzip compresses data.
func Gzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		return nil, fmt.Errorf("gzip write: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("gzip close: %w", err)
	}
	return buf.Bytes(), nil
}

// Gunzip decompresses gzipped data.
func Gunzip(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("gunzip reader: %w", err)
	}
	defer r.Close()
	return io.ReadAll(r)
}
