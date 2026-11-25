package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	tests := []struct {
		name     string
		body     string
		wantName string
		wantErr  bool
	}{
		{name: "valid object", body: `{"name":"Ana"}`, wantName: "Ana"},
		{name: "valid object with trailing whitespace", body: "{\"name\":\"Ana\"}\n", wantName: "Ana"},
		{name: "malformed JSON", body: `{"name":`, wantErr: true},
		{name: "unknown field", body: `{"name":"Ana","admin":true}`, wantErr: true},
		{name: "trailing data", body: `{"name":"Ana"}{"name":"Beto"}`, wantErr: true},
		{name: "empty body", body: ``, wantErr: true},
		{name: "too large", body: `{"name":"` + strings.Repeat("a", MaxBodyBytes) + `"}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			w := httptest.NewRecorder()

			var got payload
			err := DecodeJSON(w, r, &got)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("DecodeJSON() = %+v, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeJSON() error = %v", err)
			}
			if got.Name != tt.wantName {
				t.Errorf("Name = %q, want %q", got.Name, tt.wantName)
			}
		})
	}
}
