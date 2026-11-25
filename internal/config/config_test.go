package config

import "testing"

func TestLoad(t *testing.T) {
	tests := []struct {
		name        string
		port        string
		databaseURL string
		want        Config
		wantErr     bool
	}{
		{
			name:        "defaults port to 8080",
			databaseURL: "postgres://localhost/db",
			want:        Config{Port: 8080, DatabaseURL: "postgres://localhost/db"},
		},
		{
			name:        "reads PORT",
			port:        "9090",
			databaseURL: "postgres://localhost/db",
			want:        Config{Port: 9090, DatabaseURL: "postgres://localhost/db"},
		},
		{
			name:        "rejects non-numeric PORT",
			port:        "abc",
			databaseURL: "postgres://localhost/db",
			wantErr:     true,
		},
		{
			name:        "rejects out-of-range PORT",
			port:        "70000",
			databaseURL: "postgres://localhost/db",
			wantErr:     true,
		},
		{
			name:    "requires DATABASE_URL",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PORT", tt.port)
			t.Setenv("DATABASE_URL", tt.databaseURL)

			got, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Load() = %+v, want an error", got)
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
