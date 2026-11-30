// Package config loads the server settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const defaultPort = 8080

// Config holds the settings the server needs at startup.
type Config struct {
	Port        int
	DatabaseURL string

	// SupabaseURL is the Supabase project URL, without a trailing slash.
	SupabaseURL string
	// SupabaseServiceKey is the secret server-side key. Never log it.
	SupabaseServiceKey string
	// SupabaseBucket is the private Storage bucket that holds book files.
	SupabaseBucket string
}

// Load reads and validates the configuration from the environment. Its
// errors name the variable at fault and never include a secret's value.
func Load() (Config, error) {
	cfg := Config{Port: defaultPort}

	if v := os.Getenv("PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("PORT must be a number between 1 and 65535, got %q", v)
		}
		cfg.Port = port
	}

	cfg.DatabaseURL = os.Getenv("DATABASE_URL")
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}

	cfg.SupabaseURL = strings.TrimRight(os.Getenv("SUPABASE_URL"), "/")
	if cfg.SupabaseURL == "" {
		return Config{}, errors.New("SUPABASE_URL is required")
	}
	if u, err := url.Parse(cfg.SupabaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, errors.New("SUPABASE_URL must be an absolute http or https URL")
	}

	cfg.SupabaseServiceKey = os.Getenv("SUPABASE_SERVICE_KEY")
	if cfg.SupabaseServiceKey == "" {
		return Config{}, errors.New("SUPABASE_SERVICE_KEY is required")
	}

	cfg.SupabaseBucket = os.Getenv("SUPABASE_BUCKET")
	if cfg.SupabaseBucket == "" {
		return Config{}, errors.New("SUPABASE_BUCKET is required")
	}

	return cfg, nil
}
