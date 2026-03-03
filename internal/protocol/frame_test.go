package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"testing"
)

func TestEncodeFrame_Uncompressed(t *testing.T) {
	payload := []byte("hello")
	frame := EncodeFrame(payload, false)

	if frame[0] != 0x00 {
		t.Errorf("expected magic 0x00, got 0x%02x", frame[0])
	}
	length := binary.BigEndian.Uint32(frame[1:5])
	if length != uint32(len(payload)) {
		t.Errorf("expected length %d, got %d", len(payload), length)
	}
	if !bytes.Equal(frame[5:], payload) {
		t.Errorf("payload mismatch")
	}
}

func TestEncodeFrame_Compressed(t *testing.T) {
	payload := []byte("hello")
	frame := EncodeFrame(payload, true)

	if frame[0] != 0x01 {
		t.Errorf("expected magic 0x01, got 0x%02x", frame[0])
	}
	length := binary.BigEndian.Uint32(frame[1:5])
	if length != uint32(len(payload)) {
		t.Errorf("expected length %d, got %d", len(payload), length)
	}
}

func TestParseFrames_SingleFrame(t *testing.T) {
	payload := []byte("test data")
	encoded := EncodeFrame(payload, false)

	frames, remaining := ParseFrames(encoded)
	if len(frames) != 1 {
		t.Fatalf("expected 1 frame, got %d", len(frames))
	}
	if len(remaining) != 0 {
		t.Errorf("expected no remaining, got %d bytes", len(remaining))
	}
	if frames[0].Type != FrameProto {
		t.Errorf("expected FrameProto, got %d", frames[0].Type)
	}
	if !bytes.Equal(frames[0].Payload, payload) {
		t.Errorf("payload mismatch")
	}
}

func TestParseFrames_MultipleFrames(t *testing.T) {
	f1 := EncodeFrame([]byte("first"), false)
	f2 := EncodeFrame([]byte("second"), true)
	data := append(f1, f2...)

	frames, remaining := ParseFrames(data)
	if len(frames) != 2 {
		t.Fatalf("expected 2 frames, got %d", len(frames))
	}
	if len(remaining) != 0 {
		t.Errorf("expected no remaining, got %d bytes", len(remaining))
	}
	if !bytes.Equal(frames[0].Payload, []byte("first")) {
		t.Errorf("first frame payload mismatch")
	}
	if frames[1].Type != FrameProtoGzip {
		t.Errorf("expected FrameProtoGzip, got %d", frames[1].Type)
	}
}

func TestParseFrames_IncompleteFrame(t *testing.T) {
	payload := []byte("complete data here")
	encoded := EncodeFrame(payload, false)
	// Truncate to simulate incomplete frame
	partial := encoded[:len(encoded)-3]

	frames, remaining := ParseFrames(partial)
	if len(frames) != 0 {
		t.Errorf("expected 0 frames, got %d", len(frames))
	}
	if !bytes.Equal(remaining, partial) {
		t.Errorf("remaining should be entire input")
	}
}

func TestParseFrames_Empty(t *testing.T) {
	frames, remaining := ParseFrames(nil)
	if len(frames) != 0 {
		t.Errorf("expected 0 frames, got %d", len(frames))
	}
	if len(remaining) != 0 {
		t.Errorf("expected no remaining, got %d bytes", len(remaining))
	}
}

func TestParseFrames_TooShortForHeader(t *testing.T) {
	frames, remaining := ParseFrames([]byte{0x00, 0x01})
	if len(frames) != 0 {
		t.Errorf("expected 0 frames, got %d", len(frames))
	}
	if len(remaining) != 2 {
		t.Errorf("expected 2 remaining bytes")
	}
}

func TestParseFrames_AllMagicBytes(t *testing.T) {
	tests := []struct {
		magic    byte
		expected FrameType
	}{
		{0x00, FrameProto},
		{0x01, FrameProtoGzip},
		{0x02, FrameJSON},
		{0x03, FrameJSONGzip},
		{0xFF, FrameProto}, // unknown defaults to FrameProto
	}

	for _, tc := range tests {
		data := make([]byte, 6)
		data[0] = tc.magic
		binary.BigEndian.PutUint32(data[1:5], 1)
		data[5] = 0x42

		frames, _ := ParseFrames(data)
		if len(frames) != 1 {
			t.Fatalf("magic 0x%02x: expected 1 frame, got %d", tc.magic, len(frames))
		}
		if frames[0].Type != tc.expected {
			t.Errorf("magic 0x%02x: expected type %d, got %d", tc.magic, tc.expected, frames[0].Type)
		}
	}
}

func TestDecompressFrame_Uncompressed(t *testing.T) {
	f := Frame{Type: FrameProto, Payload: []byte("raw data")}
	data, err := DecompressFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte("raw data")) {
		t.Errorf("expected raw data passthrough")
	}
}

func TestDecompressFrame_GzipProto(t *testing.T) {
	original := []byte("hello world compressed")
	gz, err := Gzip(original)
	if err != nil {
		t.Fatal(err)
	}

	f := Frame{Type: FrameProtoGzip, Payload: gz}
	data, err := DecompressFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, original) {
		t.Errorf("decompressed data mismatch")
	}
}

func TestDecompressFrame_GzipJSON(t *testing.T) {
	original := []byte(`{"error":"test"}`)
	gz, err := Gzip(original)
	if err != nil {
		t.Fatal(err)
	}

	f := Frame{Type: FrameJSONGzip, Payload: gz}
	data, err := DecompressFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, original) {
		t.Errorf("decompressed data mismatch")
	}
}

func TestIsJSONFrame(t *testing.T) {
	tests := []struct {
		ft   FrameType
		want bool
	}{
		{FrameProto, false},
		{FrameProtoGzip, false},
		{FrameJSON, true},
		{FrameJSONGzip, true},
	}
	for _, tc := range tests {
		f := Frame{Type: tc.ft}
		if got := f.IsJSONFrame(); got != tc.want {
			t.Errorf("FrameType %d: IsJSONFrame() = %v, want %v", tc.ft, got, tc.want)
		}
	}
}

func TestExtractJSONError_SimpleMessage(t *testing.T) {
	errJSON := map[string]any{
		"error": map[string]any{
			"code":    "resource_exhausted",
			"message": "Rate limit exceeded",
		},
	}
	data, _ := json.Marshal(errJSON)
	f := Frame{Type: FrameJSON, Payload: data}

	msg := ExtractJSONError(f)
	if msg != "resource_exhausted: Rate limit exceeded" {
		t.Errorf("got %q", msg)
	}
}

func TestExtractJSONError_NestedDetail(t *testing.T) {
	errJSON := map[string]any{
		"error": map[string]any{
			"code":    "internal",
			"message": "internal error",
			"details": []map[string]any{{
				"debug": map[string]any{
					"error": "backend error",
					"details": map[string]any{
						"title":  "Error",
						"detail": "Model not available in your region",
					},
				},
			}},
		},
	}
	data, _ := json.Marshal(errJSON)
	f := Frame{Type: FrameJSON, Payload: data}

	msg := ExtractJSONError(f)
	if msg != "Model not available in your region" {
		t.Errorf("got %q", msg)
	}
}

func TestExtractJSONError_NestedDebugError(t *testing.T) {
	errJSON := map[string]any{
		"error": map[string]any{
			"code":    "internal",
			"message": "internal error",
			"details": []map[string]any{{
				"debug": map[string]any{
					"error": "backend failure",
				},
			}},
		},
	}
	data, _ := json.Marshal(errJSON)
	f := Frame{Type: FrameJSON, Payload: data}

	msg := ExtractJSONError(f)
	if msg != "backend failure" {
		t.Errorf("got %q", msg)
	}
}

func TestExtractJSONError_NonJSONFrame(t *testing.T) {
	f := Frame{Type: FrameProto, Payload: []byte("not json")}
	msg := ExtractJSONError(f)
	if msg != "" {
		t.Errorf("expected empty, got %q", msg)
	}
}

func TestExtractJSONError_GzipJSON(t *testing.T) {
	errJSON := map[string]any{
		"error": map[string]any{
			"code":    "not_found",
			"message": "model not found",
		},
	}
	data, _ := json.Marshal(errJSON)
	gz, _ := Gzip(data)
	f := Frame{Type: FrameJSONGzip, Payload: gz}

	msg := ExtractJSONError(f)
	if msg != "not_found: model not found" {
		t.Errorf("got %q", msg)
	}
}

func TestExtractJSONError_EmptyError(t *testing.T) {
	// JSON with no error info (e.g., a trailer frame)
	data, _ := json.Marshal(map[string]any{})
	f := Frame{Type: FrameJSON, Payload: data}

	msg := ExtractJSONError(f)
	if msg != "" {
		t.Errorf("expected empty for no-error JSON, got %q", msg)
	}
}

func TestGzipGunzip_Roundtrip(t *testing.T) {
	original := []byte("The quick brown fox jumps over the lazy dog. Repeated text for compression ratio.")
	gz, err := Gzip(original)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(gz, original) {
		t.Error("compressed data should differ from original")
	}

	restored, err := Gunzip(gz)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, original) {
		t.Error("roundtrip failed")
	}
}

func TestGunzip_InvalidData(t *testing.T) {
	_, err := Gunzip([]byte("not gzip"))
	if err == nil {
		t.Error("expected error for invalid gzip data")
	}
}

func TestEncodeFrame_ParseFrames_Roundtrip(t *testing.T) {
	payloads := [][]byte{
		[]byte("short"),
		bytes.Repeat([]byte("x"), 1000),
		{},
	}

	var combined []byte
	for _, p := range payloads {
		combined = append(combined, EncodeFrame(p, false)...)
	}

	frames, remaining := ParseFrames(combined)
	if len(frames) != 3 {
		t.Fatalf("expected 3 frames, got %d", len(frames))
	}
	if len(remaining) != 0 {
		t.Errorf("expected no remaining")
	}
	for i, f := range frames {
		if !bytes.Equal(f.Payload, payloads[i]) {
			t.Errorf("frame %d payload mismatch", i)
		}
	}
}

func TestParseFrames_IncrementalFeed(t *testing.T) {
	// Simulate data arriving in small chunks
	payload := []byte("incremental test")
	encoded := EncodeFrame(payload, false)

	var buf []byte
	totalFrames := 0

	for i := range encoded {
		buf = append(buf, encoded[i])
		frames, remaining := ParseFrames(buf)
		totalFrames += len(frames)
		buf = remaining
	}

	if totalFrames != 1 {
		t.Errorf("expected 1 frame total, got %d", totalFrames)
	}
}
