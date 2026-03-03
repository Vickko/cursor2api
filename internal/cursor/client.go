package cursor

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"

	"cursor2api/internal/protocol"

	"golang.org/x/net/http2"
)

const (
	StreamChatURL      = "https://api2.cursor.sh/aiserver.v1.ChatService/StreamUnifiedChatWithTools"
	AvailableModelsURL = "https://api2.cursor.sh/aiserver.v1.AiService/AvailableModels"
)

// stdClient is reused across FetchModels calls to avoid creating a new
// connection pool on every request.
var stdClient = &http.Client{}

// NewHTTP2Client creates an http.Client that speaks HTTP/2.
// If proxyURL is non-empty, it dials through an HTTP CONNECT tunnel.
func NewHTTP2Client(proxyURL string) *http.Client {
	t2 := &http2.Transport{
		AllowHTTP: false,
	}

	if proxyURL != "" {
		pURL, err := url.Parse(proxyURL)
		if err != nil {
			slog.Error("invalid proxy URL, falling back to direct", "err", err)
		} else {
			t2.DialTLSContext = func(_ context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				return dialViaProxy(pURL, addr)
			}
		}
	}

	return &http.Client{Transport: t2}
}

// dialViaProxy establishes an HTTP CONNECT tunnel then upgrades to TLS with ALPN h2.
func dialViaProxy(proxyURL *url.URL, target string) (net.Conn, error) {
	// Connect to the proxy
	proxyAddr := proxyURL.Host
	if proxyURL.Port() == "" {
		proxyAddr = proxyURL.Hostname() + ":80"
	}

	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("proxy dial: %w", err)
	}

	// Send CONNECT
	connectReq := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	if _, err := conn.Write([]byte(connectReq)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("proxy CONNECT write: %w", err)
	}

	// Parse CONNECT response using http.ReadResponse for robustness
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: "CONNECT"})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("proxy CONNECT read: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		conn.Close()
		return nil, fmt.Errorf("proxy CONNECT failed: %s", resp.Status)
	}

	// Upgrade to TLS with ALPN h2
	host, _, _ := net.SplitHostPort(target)
	tlsConn := tls.Client(conn, &tls.Config{
		ServerName: host,
		NextProtos: []string{"h2"},
	})

	if err := tlsConn.Handshake(); err != nil {
		tlsConn.Close()
		return nil, fmt.Errorf("TLS handshake: %w", err)
	}

	return tlsConn, nil
}

// DoStreamRequest sends the framed body to the Cursor StreamChat endpoint
// and returns the response body reader. Caller must close the body.
func DoStreamRequest(ctx context.Context, client *http.Client, authToken string, body []byte, extraHeaders map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", StreamChatURL, io.NopCloser(bytes.NewReader(body)))
	if err != nil {
		return nil, err
	}

	headers := MakeHeaders(authToken)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	// Allow caller to override/add headers (like checksum from client)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	return client.Do(req)
}

// FetchModels calls the AvailableModels endpoint and returns the raw protobuf body.
// Uses a standard HTTP client (not http2.Transport) since this is a unary RPC.
func FetchModels(client *http.Client, authToken string) ([]byte, int, error) {
	req, err := http.NewRequest("POST", AvailableModelsURL, nil)
	if err != nil {
		return nil, 0, err
	}

	for k, v := range MakeModelsHeaders(authToken) {
		req.Header.Set(k, v)
	}

	// Use standard client — http2.Transport doesn't auto-decompress gzip
	resp, err := stdClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
	}

	// Manual gzip decompression if server responded with gzip
	if resp.Header.Get("Content-Encoding") == "gzip" || resp.Header.Get("Grpc-Encoding") == "gzip" {
		decoded, gzErr := gunzipBytes(data)
		if gzErr == nil {
			data = decoded
		}
	}
	// Also try gunzip if data starts with gzip magic bytes
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		decoded, gzErr := gunzipBytes(data)
		if gzErr == nil {
			data = decoded
		}
	}

	return data, resp.StatusCode, err
}

func gunzipBytes(data []byte) ([]byte, error) {
	return protocol.Gunzip(data)
}
