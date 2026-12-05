package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConnectionsDoesNotExposeUIDAsProgram(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
	}{
		{"unknown", "", ""},
		{"root-uid-only", "0", ""},
		{"uid-only", "1000", ""},
		{"executable", "/usr/bin/curl", "/usr/bin/curl"},
		{"executable-and-user", "/usr/bin/curl (cn)", "/usr/bin/curl (cn)"},
		{"numeric-executable-name", "/opt/123 (1000)", "/opt/123 (1000)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/connections" {
					t.Errorf("unexpected API path %q", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				json.NewEncoder(w).Encode(Connections{Connections: []Connection{{Metadata: ConnMetadata{ProcessPath: tc.raw}}}})
			}))
			defer server.Close()
			api := NewAPI(strings.TrimPrefix(server.URL, "http://"), "")
			got, err := api.Connections(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Connections) != 1 || got.Connections[0].Metadata.ProcessPath != tc.want {
				t.Fatalf("Connections processPath=%+v, want %q", got.Connections, tc.want)
			}
		})
	}
}
