// Package config loads the server settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

const defaultPort = 8080

// Config holds the settings the server needs at startup.
type Config struct {
	Port        int
	DatabaseURL string
}

// Load reads and validates the configuration from the environment.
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

	return cfg, nil
}
