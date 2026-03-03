package cursor

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

var (
	cachedMachineID string
	machineIDOnce   sync.Once
)

// GetMachineID reads the machine ID from Cursor's SQLite storage.
// Returns empty string if unavailable.
func GetMachineID() string {
	machineIDOnce.Do(func() {
		val, err := ReadStorageValue("storage.serviceMachineId")
		if err != nil {
			slog.Debug("could not read machine ID", "err", err)
			return
		}
		cachedMachineID = val
	})
	return cachedMachineID
}

// StorageToken holds credentials extracted from Cursor's local SQLite database.
type StorageToken struct {
	AccessToken  string
	RefreshToken string
	AuthID       string // userId from cursorAuth/cachedSignUpType or similar
}

// ReadTokenFromStorage reads the auth token directly from Cursor's local state.vscdb.
// This is the "脱库" approach — no OAuth needed if Cursor is already logged in.
func ReadTokenFromStorage() (*StorageToken, error) {
	dbPath := CursorStoragePath()
	if dbPath == "" {
		return nil, fmt.Errorf("could not determine cursor storage path")
	}

	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("cursor storage not found: %s", dbPath)
	}

	db, err := sql.Open("sqlite", dbPath+"?mode=ro")
	if err != nil {
		return nil, fmt.Errorf("open cursor storage: %w", err)
	}
	defer db.Close()

	token := &StorageToken{}

	// Read all cursorAuth keys in one query
	rows, err := db.Query("SELECT key, value FROM ItemTable WHERE key LIKE 'cursorAuth/%'")
	if err != nil {
		return nil, fmt.Errorf("query cursor auth: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			slog.Debug("skipping row scan error", "err", err)
			continue
		}
		switch key {
		case "cursorAuth/accessToken":
			token.AccessToken = value
		case "cursorAuth/refreshToken":
			token.RefreshToken = value
		case "cursorAuth/cachedSignUpType":
			// Sometimes contains "Auth_0|<userId>" or similar
			token.AuthID = value
		}
	}

	if token.AccessToken == "" {
		return nil, fmt.Errorf("no accessToken found in cursor storage")
	}

	return token, nil
}

// FormatToken formats a StorageToken into the "userId%3A%3AaccessToken" format
// used by the API's Authorization header.
func (t *StorageToken) FormatToken() string {
	if t.AuthID != "" {
		// Extract userId from authId like "Auth_0|12345"
		if parts := strings.SplitN(t.AuthID, "|", 2); len(parts) == 2 {
			return parts[1] + "%3A%3A" + t.AccessToken
		}
	}
	return t.AccessToken
}

// ReadStorageValue reads a single value from Cursor's state.vscdb ItemTable.
func ReadStorageValue(key string) (string, error) {
	dbPath := CursorStoragePath()
	if dbPath == "" {
		return "", fmt.Errorf("could not determine cursor storage path")
	}

	db, err := sql.Open("sqlite", dbPath+"?mode=ro")
	if err != nil {
		return "", fmt.Errorf("open cursor storage: %w", err)
	}
	defer db.Close()

	var value string
	err = db.QueryRow("SELECT value FROM ItemTable WHERE key = ?", key).Scan(&value)
	if err != nil {
		return "", fmt.Errorf("read key %q: %w", key, err)
	}
	return value, nil
}

// CursorStoragePath returns the platform-specific path to Cursor's state.vscdb.
func CursorStoragePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	switch runtime.GOOS {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "Cursor", "User", "globalStorage", "state.vscdb")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "state.vscdb")
	default: // linux
		return filepath.Join(home, ".config", "Cursor", "User", "globalStorage", "state.vscdb")
	}
}
