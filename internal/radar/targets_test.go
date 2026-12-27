package radar

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExactIdentity(t *testing.T) {
	for _, target := range []Target{Home, Health, Status} {
		if m := Match("pilot", target.ID, target.URL); m == nil || *m != target {
			t.Fatal(target.URL)
		}
		if Match("other", target.ID, target.URL) != nil || Match("pilot", "private", target.URL) != nil || Match("pilot", target.ID, target.URL+"?elsewhere") != nil {
			t.Fatal("changed unrelated check semantics")
		}
	}
}

func TestRepresentations(t *testing.T) {
	home := `<!doctype html><head><link rel="canonical" href="https://pninefive.xyz/"/></head>`
	status := `<!doctype html><head><link rel="canonical" href="https://pninefive.xyz/status/pilot"/></head>`
	ok := `{"api":"online","worker":"online"}`
	for _, tc := range []struct {
		target     Target
		code       int
		kind, body string
		want       bool
	}{
		{Home, 200, "text/html; charset=UTF-8", home, true},
		{Home, 200, "application/json", `{"service":"pninefive"}`, false},
		{Home, 200, "text/html", "<html>Welcome</html>", false},
		{Home, 200, "text/html", status, false},
		{Home, 302, "text/html", home, false},
		{Home, 206, "text/html", home, false},
		{Home, 200, "text/html", strings.Repeat(" ", 4096) + home, false},
		{Status, 200, "text/html", status, true},
		{Status, 200, "text/html", home, false},
		{Health, 200, "application/json", ok, true},
		{Health, 200, "application/json", `{"api":"online","worker":"offline"}`, false},
		{Health, 200, "application/json", ok + " invalid", false},
		{Health, 200, "text/html", ok, false},
		{Health, 503, "application/json", ok, false},
	} {
		res := &http.Response{StatusCode: tc.code, Header: http.Header{"Content-Type": {tc.kind}}, Body: io.NopCloser(strings.NewReader(tc.body))}
		if tc.target.Valid(res) != tc.want {
			t.Errorf("url=%s code=%d kind=%s expected valid=%v", tc.target.URL, tc.code, tc.kind, tc.want)
		}
	}
}
