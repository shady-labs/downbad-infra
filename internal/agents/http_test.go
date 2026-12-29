package agents

import (
	"net/http/httptest"
	"testing"
)

func TestAgentRouteBoundaries(t *testing.T) {
	// These requests must be rejected before any database operation.
	for _, tc := range []struct {
		method, path, workspace string
		status                  int
	}{
		{"GET", "/v1/agent/updates", "", 401},
		{"POST", "/v1/agent/report", "", 401},
		{"POST", "/v1/agent/report", "team", 404},
		{"DELETE", "/v1/servers/abc/history", "team", 404},
		{"GET", "/v1/servers/abc/uptime-hint", "team", 404},
		{"POST", "/v1/servers/abc/updates", "team", 404},
		{"GET", "/v1/servers/abc%2Fhistory", "team", 404},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		token := "Bearer " + newKey("ova_")
		r.Header.Add("Authorization", token)
		r.Header.Add("Authorization", token)
		w := httptest.NewRecorder()
		Server{}.Serve(w, r, tc.workspace)
		if w.Code != tc.status {
			t.Errorf("%s %s workspace %q returned %d, want %d", tc.method, tc.path, tc.workspace, w.Code, tc.status)
		}
	}
}
