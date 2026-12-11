package config

import (
	"encoding/json"
	"errors"
	"os"
	"time"
)

// Config holds runtime configuration for val-shop-bot.
type Config struct {
	ListenAddr          string   `json:"listen_addr"`
	CredentialsFile     string   `json:"credentials_file"`
	RefreshTimesCST     []string `json:"refresh_times_cst"`
	PollIntervalMinutes int      `json:"poll_interval_minutes"`
	WebhookURL          string   `json:"webhook_url"`
}

// DefaultConfig returns sensible defaults aligned with CN server daily reset.
func DefaultConfig() Config {
	return Config{
		ListenAddr:          ":8080",
		CredentialsFile:     "credentials.json",
		RefreshTimesCST:     []string{"05:05", "08:05"},
		PollIntervalMinutes: 0,
	}
}

// LoadConfig reads a JSON config file, falling back to DefaultConfig if missing.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}
	if cfg.CredentialsFile == "" {
		cfg.CredentialsFile = "credentials.json"
	}
	return cfg, nil
}

// Credentials holds the mval session tokens obtained from WeChat QR login.
type Credentials struct {
	UserID      string    `json:"user_id"`
	TID         string    `json:"tid"`
	OpenID      string    `json:"openid,omitempty"`
	AccessToken string    `json:"access_token,omitempty"`
	LoginType   string    `json:"login_type,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Valid reports whether the minimum required credentials for store queries exist.
func (c Credentials) Valid() bool {
	return c.UserID != "" && c.TID != ""
}

// LoadCredentials reads credentials from disk.
func LoadCredentials(path string) (Credentials, error) {
	var creds Credentials
	data, err := os.ReadFile(path)
	if err != nil {
		return creds, err
	}
	err = json.Unmarshal(data, &creds)
	return creds, err
}

// SaveCredentials writes credentials to disk with 0600 permissions.
func SaveCredentials(path string, creds Credentials) error {
	if creds.UpdatedAt.IsZero() {
		creds.UpdatedAt = time.Now()
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0600)
}
