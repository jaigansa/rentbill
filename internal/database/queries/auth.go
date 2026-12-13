package queries

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"rentbill/internal/database"
)

const pinHashIterations = 10000

// hashPIN generates a salted iterative SHA-256 hash: "<saltHex>:<digestHex>".
func hashPIN(pin string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	digest := derivePINHash(pin, salt)
	return hex.EncodeToString(salt) + ":" + hex.EncodeToString(digest), nil
}

func derivePINHash(pin string, salt []byte) []byte {
	data := make([]byte, 0, len(salt)+len(pin))
	data = append(data, salt...)
	data = append(data, []byte(pin)...)
	sum := sha256.Sum256(data)
	for i := 1; i < pinHashIterations; i++ {
		h := sha256.New()
		h.Write(sum[:])
		h.Write(salt)
		h.Sum(sum[:0])
	}
	return sum[:]
}

func legacySimpleHash(s string) string {
	var h uint32
	for i := 0; i < len(s); i++ {
		h = 31*h + uint32(s[i])
	}
	return fmt.Sprintf("%x", h)
}

// IsPINEnabled checks if a PIN is configured (supports current app_pin and legacy app_pin_enabled).
func IsPINEnabled(db *database.DB) (bool, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = 'app_pin'`).Scan(&value)
	if err == nil && value != "" {
		return true, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}

	var legacyEnabled, legacyHash string
	_ = db.QueryRow(`SELECT value FROM app_settings WHERE key = 'app_pin_enabled'`).Scan(&legacyEnabled)
	_ = db.QueryRow(`SELECT value FROM app_settings WHERE key = 'app_pin_hash'`).Scan(&legacyHash)
	return legacyEnabled == "true" && legacyHash != "", nil
}

// SetPIN stores a 4-digit PIN (salted iterative SHA-256).
func SetPIN(db *database.DB, pin string) error {
	if len(pin) != 4 {
		return fmt.Errorf("PIN must be exactly 4 digits")
	}
	for _, c := range pin {
		if c < '0' || c > '9' {
			return fmt.Errorf("PIN must contain only digits")
		}
	}
	hashed, err := hashPIN(pin)
	if err != nil {
		return err
	}
	_, err = db.Exec(`
		INSERT INTO app_settings(key, value) VALUES('app_pin', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, hashed)
	return err
}

// VerifyPIN checks a 4-digit PIN against the stored hash (and legacy SHA-256 / polynomial hashes).
func VerifyPIN(db *database.DB, pin string) (bool, error) {
	var stored string
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = 'app_pin'`).Scan(&stored)
	if err == sql.ErrNoRows || stored == "" {
		var legacyEnabled, legacyHash string
		_ = db.QueryRow(`SELECT value FROM app_settings WHERE key = 'app_pin_enabled'`).Scan(&legacyEnabled)
		_ = db.QueryRow(`SELECT value FROM app_settings WHERE key = 'app_pin_hash'`).Scan(&legacyHash)
		if legacyEnabled == "true" && legacyHash != "" {
			sum := sha256.Sum256([]byte(pin))
			hexSum := hex.EncodeToString(sum[:])
			if subtle.ConstantTimeCompare([]byte(hexSum), []byte(legacyHash)) == 1 {
				if upgraded, err := hashPIN(pin); err == nil {
					_, _ = db.Exec(`INSERT INTO app_settings(key, value) VALUES('app_pin', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, upgraded)
				}
				return true, nil
			}
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}

	parts := strings.SplitN(stored, ":", 2)
	if len(parts) == 2 {
		salt, err := hex.DecodeString(parts[0])
		if err != nil {
			return false, nil
		}
		expected, err := hex.DecodeString(parts[1])
		if err != nil {
			return false, nil
		}
		actual := derivePINHash(pin, salt)
		return subtle.ConstantTimeCompare(actual, expected) == 1, nil
	}

	// Legacy fallback: verify and upgrade hash in place.
	if subtle.ConstantTimeCompare([]byte(legacySimpleHash(pin)), []byte(stored)) == 1 {
		if upgraded, err := hashPIN(pin); err == nil {
			_, _ = db.Exec(`UPDATE app_settings SET value = ? WHERE key = 'app_pin'`, upgraded)
		}
		return true, nil
	}
	return false, nil
}

// DisablePIN removes the PIN and all sessions.
func DisablePIN(db *database.DB) error {
	return database.DisablePIN(db)
}

// CreateSession creates a new session token.
func CreateSession(db *database.DB, token string) error {
	now := database.Now()
	_, err := db.Exec(`
		INSERT INTO app_sessions(token, created_at, last_active)
		VALUES (?, ?, ?)
		ON CONFLICT(token) DO UPDATE SET last_active = excluded.last_active`,
		token, now, now,
	)
	return err
}

// ValidateSession checks if a session token exists and is not expired (30 days).
func ValidateSession(db *database.DB, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	var lastActive string
	err := db.QueryRow(`SELECT last_active FROM app_sessions WHERE token = ?`, token).Scan(&lastActive)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	t, err := parseTime(lastActive)
	if err != nil {
		return false, err
	}

	if time.Since(t) > 30*24*time.Hour {
		_, _ = db.Exec(`DELETE FROM app_sessions WHERE token = ?`, token)
		return false, nil
	}

	// Update last_active.
	_, err = db.Exec(`UPDATE app_sessions SET last_active = ? WHERE token = ?`, database.Now(), token)
	return err == nil, nil
}

// RevokeSession deletes a session token.
func RevokeSession(db *database.DB, token string) error {
	_, err := db.Exec(`DELETE FROM app_sessions WHERE token = ?`, token)
	return err
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02 15:04:05", s)
}
