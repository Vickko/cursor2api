package cursor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// LoginResult contains the result of an OAuth login flow.
type LoginResult struct {
	Token       string
	AccessToken string
	AuthID      string
}

// GenerateLoginURL creates a PKCE-based OAuth login URL for Cursor.
// Returns the URL the user should open, and the verifier/uuid needed for polling.
func GenerateLoginURL() (loginURL, loginUUID, verifier string) {
	verifier, challenge := generatePKCE()
	loginUUID = uuid.New().String()
	loginURL = fmt.Sprintf("https://www.cursor.com/loginDeepControl?challenge=%s&uuid=%s&mode=login", challenge, loginUUID)
	return
}

// PollForToken polls Cursor's auth endpoint until a token is available or context is cancelled.
func PollForToken(ctx context.Context, loginUUID, verifier string) (*LoginResult, error) {
	client := &http.Client{Timeout: 5 * time.Second}

	for {
		result, err := queryAuthPoll(ctx, client, loginUUID, verifier)
		if err == nil && result != nil {
			return result, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

func generatePKCE() (verifier, challenge string) {
	b := make([]byte, 43)
	rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(h[:])
	return
}

func queryAuthPoll(ctx context.Context, client *http.Client, loginUUID, verifier string) (*LoginResult, error) {
	url := fmt.Sprintf("https://api2.cursor.sh/auth/poll?uuid=%s&verifier=%s", loginUUID, verifier)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}

	accessToken, _ := raw["accessToken"].(string)
	authID, _ := raw["authId"].(string)

	var token string
	if parts := strings.SplitN(authID, "|", 2); len(parts) == 2 {
		token = parts[1] + "%3A%3A" + accessToken
	} else {
		token = accessToken
	}

	return &LoginResult{
		Token:       token,
		AccessToken: accessToken,
		AuthID:      authID,
	}, nil
}
