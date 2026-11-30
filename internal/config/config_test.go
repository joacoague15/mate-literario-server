package config

import (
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
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
