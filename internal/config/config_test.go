package config

import (
	"reflect"
	"strings"
	"testing"
)

// validEnv is a complete environment; each test changes what it needs.
func validEnv() map[string]string {
	return map[string]string{
		"PORT":                 "",
		"DATABASE_URL":         "postgres://localhost/db",
		"SUPABASE_URL":         "https://abc.supabase.co",
		"SUPABASE_SERVICE_KEY": "secret-key",
		"SUPABASE_BUCKET":      "books",
		"CORS_ALLOWED_ORIGINS": "",
	}
}

func TestLoad(t *testing.T) {
	base := Config{
		Port:               8080,
		DatabaseURL:        "postgres://localhost/db",
		SupabaseURL:        "https://abc.supabase.co",
		SupabaseServiceKey: "secret-key",
		SupabaseBucket:     "books",
	}
	withPort := base
	withPort.Port = 9090
	local := base
	local.SupabaseURL = "http://localhost:54321"
	oneOrigin := base
	oneOrigin.CORSAllowedOrigins = []string{"http://localhost:5173"}
	twoOrigins := base
	twoOrigins.CORSAllowedOrigins = []string{"http://localhost:5173", "https://club.example.com"}
	repeated := base
	repeated.CORSAllowedOrigins = []string{"https://club.example.com", "https://club.example.com"}
	otherForms := base
	otherForms.CORSAllowedOrigins = []string{"https://club.example.com:8443", "http://127.0.0.1:3000", "http://[::1]:5173"}
	cors := func(v string) map[string]string { return map[string]string{"CORS_ALLOWED_ORIGINS": v} }

	tests := []struct {
		name    string
		set     map[string]string // overrides on top of validEnv
		want    Config
		wantErr string // a variable name the error must mention; "" means success
	}{
		{name: "defaults port to 8080", want: base},
		{name: "reads PORT", set: map[string]string{"PORT": "9090"}, want: withPort},
		{name: "rejects non-numeric PORT", set: map[string]string{"PORT": "abc"}, wantErr: "PORT"},
		{name: "rejects out-of-range PORT", set: map[string]string{"PORT": "70000"}, wantErr: "PORT"},
		{name: "requires DATABASE_URL", set: map[string]string{"DATABASE_URL": ""}, wantErr: "DATABASE_URL"},
		{name: "requires SUPABASE_URL", set: map[string]string{"SUPABASE_URL": ""}, wantErr: "SUPABASE_URL"},
		{name: "requires SUPABASE_SERVICE_KEY", set: map[string]string{"SUPABASE_SERVICE_KEY": ""}, wantErr: "SUPABASE_SERVICE_KEY"},
		{name: "requires SUPABASE_BUCKET", set: map[string]string{"SUPABASE_BUCKET": ""}, wantErr: "SUPABASE_BUCKET"},
		{name: "trims trailing slashes from SUPABASE_URL", set: map[string]string{"SUPABASE_URL": "https://abc.supabase.co//"}, want: base},
		{name: "accepts an http SUPABASE_URL", set: map[string]string{"SUPABASE_URL": "http://localhost:54321"}, want: local},
		{name: "rejects a SUPABASE_URL without a scheme", set: map[string]string{"SUPABASE_URL": "abc.supabase.co"}, wantErr: "SUPABASE_URL"},
		{name: "rejects a SUPABASE_URL with another scheme", set: map[string]string{"SUPABASE_URL": "ftp://abc.supabase.co"}, wantErr: "SUPABASE_URL"},
		{name: "rejects a SUPABASE_URL without a host", set: map[string]string{"SUPABASE_URL": "https://"}, wantErr: "SUPABASE_URL"},
		{name: "rejects an unparseable SUPABASE_URL", set: map[string]string{"SUPABASE_URL": "https://abc def/%zz"}, wantErr: "SUPABASE_URL"},

		{name: "reads one origin", set: cors("http://localhost:5173"), want: oneOrigin},
		{name: "reads two origins and trims spaces", set: cors(" http://localhost:5173 , https://club.example.com "), want: twoOrigins},
		{name: "accepts a repeated origin", set: cors("https://club.example.com,https://club.example.com"), want: repeated},
		{name: "accepts a port, an IPv4 host, and an IPv6 host", set: cors("https://club.example.com:8443,http://127.0.0.1:3000,http://[::1]:5173"), want: otherForms},
		{name: "rejects an empty origin entry", set: cors("http://localhost:5173,"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects a blank origin list", set: cors(" "), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects the wildcard", set: cors("*"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects a wildcard host", set: cors("https://*.example.com"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin without a scheme", set: cors("club.example.com"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with another scheme", set: cors("ftp://club.example.com"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects the null origin", set: cors("null"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin without a host", set: cors("https://"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with only a port", set: cors("http://:5173"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with a trailing slash", set: cors("http://localhost:5173/"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with a path", set: cors("https://club.example.com/app"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with a query", set: cors("https://club.example.com?a=1"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with a fragment", set: cors("https://club.example.com#top"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an origin with user information", set: cors("https://user@club.example.com"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an upper-case origin", set: cors("https://Club.example.com"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an upper-case scheme", set: cors("HTTPS://club.example.com"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects the default https port", set: cors("https://club.example.com:443"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects the default http port", set: cors("http://localhost:80"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects a bare trailing question mark", set: cors("http://localhost:5173?"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects a bare trailing hash", set: cors("http://localhost:5173#"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects an empty port", set: cors("http://localhost:"), wantErr: "CORS_ALLOWED_ORIGINS"},
		{name: "rejects one bad origin among good ones", set: cors("http://localhost:5173,https://club.example.com/"), wantErr: "CORS_ALLOWED_ORIGINS"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := validEnv()
			for k, v := range tt.set {
				env[k] = v
			}
			for k, v := range env {
				t.Setenv(k, v)
			}

			got, err := Load()
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() = %+v, want an error", got)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %q, want it to name %s", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "secret-key") {
					t.Errorf("error = %q leaks the service key", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
