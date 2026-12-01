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

	// CORSAllowedOrigins lists the exact origins whose browser pages may call
	// the API. Empty means none.
	CORSAllowedOrigins []string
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

	origins, err := parseOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if err != nil {
		return Config{}, err
	}
	cfg.CORSAllowedOrigins = origins

	return cfg, nil
}

// parseOrigins reads a comma-separated list of origins. An empty value means
// no origin is allowed.
func parseOrigins(v string) ([]string, error) {
	if v == "" {
		return nil, nil
	}
	var origins []string
	for _, entry := range strings.Split(v, ",") {
		entry = strings.TrimSpace(entry)
		if reason := originProblem(entry); reason != "" {
			return nil, fmt.Errorf("CORS_ALLOWED_ORIGINS entry %q %s; write it as a browser sends it, like https://club.example.com or http://localhost:5173", entry, reason)
		}
		origins = append(origins, entry)
	}
	return origins, nil
}

// originProblem says why entry is not an origin in the exact form a browser
// sends, or returns "" when it is. Origins are matched as plain strings, so
// an entry in any other form could never match a request.
func originProblem(entry string) string {
	if entry == "" {
		return "is empty"
	}
	if strings.Contains(entry, "*") {
		return "contains a wildcard"
	}
	if entry != strings.ToLower(entry) {
		return "contains an upper-case letter"
	}
	u, err := url.Parse(entry)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "must start with http:// or https://"
	}
	if u.Hostname() == "" {
		return "has no host"
	}
	// "http://host:" parses with an empty port; no browser sends that.
	if u.Scheme+"://"+u.Host != entry || strings.HasSuffix(u.Host, ":") {
		return "must be only a scheme, a host, and an optional port"
	}
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		return "names the default port, which a browser leaves out"
	}
	return ""
}
