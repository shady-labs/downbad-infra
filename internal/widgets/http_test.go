package widgets

import (
	"strings"
	"testing"
)

func TestOrigins(t *testing.T) {
	for _, origin := range []string{
		"https://muktanshu.xyz", "https://www.example.com", "https://example.com:8443", "https://xn--bcher-kva.example",
		"http://localhost:3000", "http://127.0.0.1:5173", "https://a.b-c.d", "https://example.com:65535",
	} {
		if !validOrigin(origin) {
			t.Errorf("rejected %s", origin)
		}
	}
	for _, origin := range []string{
		"", "muktanshu.xyz", "http://muktanshu.xyz", "https://Muktanshu.xyz", "https://muktanshu.xyz/", "https://muktanshu.xyz/path",
		"https://muktanshu.xyz?x", "https://muktanshu.xyz#x", "https://*.example.com", "https://user@example.com", "https://example.com:0",
		"https://example.com:65536", "https://example.com:080", "https://-bad.example", "https://bad-.example", "https://example..com",
		"https://example.com.", "http://localhost", "http://localhost:0", "http://127.0.0.2:3000", "http://[::1]:3000",
		"https://example.com 'unsafe-inline'", "https://example.com;", "https://" + strings.Repeat("a", 64) + ".com",
		"https://" + strings.Repeat("abcdefgh.", 30) + "com",
	} {
		if validOrigin(origin) {
			t.Errorf("accepted %q", origin)
		}
	}
}

func TestFields(t *testing.T) {
	valid := func() map[string]any {
		return map[string]any{"name": "Legion", "metrics": []any{"cpu", "network"}, "range": "24h", "anySite": false,
			"origins": []any{"https://muktanshu.xyz"}, "enabled": true}
	}
	w, e := fields(valid())
	if e != nil || w.Name != "Legion" || len(w.Metrics) != 2 || w.Range != "24h" || w.AnySite || len(w.Origins) != 1 || !w.Enabled {
		t.Fatalf("valid widget rejected: %v %+v", e, w)
	}
	for name, change := range map[string]func(map[string]any){
		"missing name":     func(b map[string]any) { delete(b, "name") },
		"blank name":       func(b map[string]any) { b["name"] = "  " },
		"long name":        func(b map[string]any) { b["name"] = strings.Repeat("x", 41) },
		"no metrics":       func(b map[string]any) { b["metrics"] = []any{} },
		"metrics string":   func(b map[string]any) { b["metrics"] = "cpu" },
		"unknown metric":   func(b map[string]any) { b["metrics"] = []any{"gpu"} },
		"duplicate metric": func(b map[string]any) { b["metrics"] = []any{"cpu", "cpu"} },
		"five metrics":     func(b map[string]any) { b["metrics"] = []any{"cpu", "memory", "disk", "network", "cpu"} },
		"bad range":        func(b map[string]any) { b["range"] = "30d" },
		"missing anySite":  func(b map[string]any) { delete(b, "anySite") },
		"string anySite":   func(b map[string]any) { b["anySite"] = "false" },
		"missing origins":  func(b map[string]any) { delete(b, "origins") },
		"bad origin":       func(b map[string]any) { b["origins"] = []any{"https://example.com/"} },
		"origin number":    func(b map[string]any) { b["origins"] = []any{1} },
		"eleven origins": func(b map[string]any) {
			list := []any{}
			for range 11 {
				list = append(list, "https://example.com")
			}
			b["origins"] = list
		},
		"missing enabled": func(b map[string]any) { delete(b, "enabled") },
	} {
		body := valid()
		change(body)
		if _, e := fields(body); e == nil || e.Status != 400 {
			t.Errorf("%s: expected 400, got %v", name, e)
		}
	}
	body := valid()
	body["name"] = strings.Repeat("é", 40)
	body["metrics"] = []any{"network", "disk", "memory", "cpu"}
	body["origins"] = []any{}
	if _, e := fields(body); e != nil {
		t.Fatalf("boundary widget rejected: %v", e)
	}
}
