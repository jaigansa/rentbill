package queries

import (
	"database/sql"
	"fmt"
	"rentbill/internal/database"
)

// SetSetting inserts or updates a key/value setting.
func SetSetting(db *database.DB, key, value string) error {
	_, err := db.Exec(`
		INSERT INTO app_settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// GetSetting returns the value for a key, or empty string if not found.
func GetSetting(db *database.DB, key string) (string, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return value, nil
}

// GetSettingInt returns the setting as an int, or defaultVal if not found/invalid.
func GetSettingInt(db *database.DB, key string, defaultVal int) (int, error) {
	val, err := GetSetting(db, key)
	if err != nil {
		return 0, err
	}
	if val == "" {
		return defaultVal, nil
	}
	var n int
	_, err = fmt.Sscanf(val, "%d", &n)
	if err != nil {
		return defaultVal, nil
	}
	return n, nil
}
