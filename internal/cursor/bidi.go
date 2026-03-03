package cursor

import (
	"context"
	"io"
	"net/http"
)

// BidiStream represents a bidirectional HTTP/2 stream to the Cursor API.
// The initial request body is sent immediately; additional data (tool results)
// can be written via WriteFrame while simultaneously reading from the response.
type BidiStream struct {
	pw     *io.PipeWriter
	resp   *http.Response
	cancel context.CancelFunc
}

// OpenBidiStream opens a bidirectional HTTP/2 stream to the Cursor chat endpoint.
// The initialBody is sent as the first ConnectRPC frame. Additional frames can be
// written via WriteFrame. The caller must call Close when done.
func OpenBidiStream(ctx context.Context, client *http.Client, authToken string, initialBody []byte, extraHeaders map[string]string) (*BidiStream, error) {
	pr, pw := io.Pipe()

	streamCtx, cancel := context.WithCancel(ctx)

	// Write initial body in a goroutine — io.Pipe synchronizes with the reader.
	go func() {
		_, _ = pw.Write(initialBody)
		// Don't close pw — we may write more frames (tool results).
	}()

	req, err := http.NewRequestWithContext(streamCtx, "POST", StreamChatURL, pr)
	if err != nil {
		cancel()
		pw.Close()
		return nil, err
	}

	headers := MakeHeaders(authToken)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		cancel()
		pw.Close()
		return nil, err
	}

	return &BidiStream{
		pw:     pw,
		resp:   resp,
		cancel: cancel,
	}, nil
}

// WriteFrame writes a ConnectRPC-framed message to the request stream.
func (b *BidiStream) WriteFrame(data []byte) error {
	_, err := b.pw.Write(data)
	return err
}

// Response returns the HTTP response for reading frames from the server.
func (b *BidiStream) Response() *http.Response {
	return b.resp
}

// StatusCode returns the HTTP status code of the response.
func (b *BidiStream) StatusCode() int {
	if b.resp != nil {
		return b.resp.StatusCode
	}
	return 0
}

// Close shuts down both sides of the bidi stream.
func (b *BidiStream) Close() {
	b.pw.Close()
	if b.resp != nil {
		b.resp.Body.Close()
	}
	b.cancel()
}
