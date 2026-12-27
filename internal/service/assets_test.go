package service

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run before the fixture adds any monitors. Use the real CLI and router.
func checkAssets(t *testing.T, request assistantRequest, seed func(string, ...any), owner, other, first, second, legacy, unrelated, visit, cli, url string) {
	t.Helper()
	const origin = "http://localhost:3000"
	const path = "/v1/assets"
	const dashboard = "/app/api/assets"
	const keys = "/app/api/developers"
	issue := func(scope string) (string, string) {
		t.Helper()
		var grant struct {
			Token string
			Key   struct{ ID string }
		}
		raw := request("POST", keys, first, "", fmt.Sprintf(`{"name":"assets","scopes":[%q],"expiresInDays":1}`, scope), origin, 201, owner)
		if json.Unmarshal([]byte(raw), &grant) != nil || grant.Token == "" || grant.Key.ID == "" {
			t.Fatal("missing scoped key")
		}
		return grant.Token, grant.Key.ID
	}
	read, rid := issue("assets:read")
	write, wid := issue("assets:write")
	run := func(key string, success bool, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), cli, append([]string{"--json", "assets"}, args...)...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "DOWNBAD_URL=" + url, "DOWNBAD_TOKEN=" + key}
		data, err := cmd.CombinedOutput()
		if (err == nil) != success || strings.Contains(string(data), key) {
			t.Fatal("unexpected CLI result for", args[0])
		}
		return string(data)
	}
	request("GET", path, "", "", "", "", 401)
	request("GET", path, "", legacy, "", "", 403)
	request("GET", path, "", unrelated, "", "", 403)
	request("GET", path, "", read, "", "", 403, other)
	request("GET", dashboard, first, "", "", origin, 403)
	request("GET", dashboard, first, read, "", origin, 403, owner)
	request("GET", "/admin/workspace/"+visit+"/api/assets", first, "", "", origin, 404)
	request("POST", dashboard, first, "", "{}", origin, 403, other)
	tools := request("POST", "/mcp", "", read, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "", 200)
	if strings.Contains(tools, "list_assets") {
		t.Fatal("inventory exposed in MCP")
	}
	run(write, false, "list")
	if empty := run(read, true, "list"); !strings.Contains(empty, `"ratio":null`) || !strings.Contains(empty, `"items":[]`) {
		t.Fatal("expected empty inventory")
	}

	const base = `{"kind":"host","source":"manual","sourceId":"node-7","environment":"prod","owner":"platform","name":"api.example.invalid","checks":[] }`
	file := filepath.Join(t.TempDir(), "host.json")
	record := func(key, body string, success bool) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return run(key, success, "record", file)
	}
	record(read, base, false)
	record(write, `{"workspace":"other"}`, false)
	record(write, "bad json", false)
	firstID := record(write, base, true)
	if !strings.Contains(firstID, `"id":"`) || firstID != record(write, base, true) {
		t.Fatal("replay changed asset ID")
	}
	if data := run(read, true, "list"); !strings.Contains(data, `"ratio":null`) || !strings.Contains(data, `"lastObservedAt":null`) {
		t.Fatal("registration inferred an observation")
	}
	request("POST", path, "", write, strings.Replace(base, "api.example", "different.example", 1), "", 409)
	now := time.Now().UnixMilli()
	snap := func(ts int64) string {
		return strings.Replace(base, "[]", fmt.Sprintf(`[
            {"name":"tls","enabled":true,"supported":true,"freshForSeconds":3600,"lastResultAt":%d},
            {"name":"patch","enabled":true,"supported":true,"freshForSeconds":60,"lastResultAt":1},
            {"name":"access","enabled":true,"supported":true,"freshForSeconds":60},
            {"name":"dns","enabled":false,"supported":true,"freshForSeconds":60},
            {"name":"image","enabled":false,"supported":false,"freshForSeconds":60}]`, ts), 1)
	}
	if firstID != record(write, snap(now), true) {
		t.Fatal("update changed asset ID")
	}
	request("POST", path, "", write, snap(now-1), "", 409)
	request("POST", path, "", write, snap(now+3600000), "", 400)
	request("POST", path, "", write, strings.Replace(snap(now), `"tls"`, `"access"`, 1), "", 400)
	request("POST", dashboard, first, "", strings.Replace(base, "prod", "stage", 1), origin, 200, owner)
	request("POST", dashboard, first, "", strings.Replace(base, "manual", "ci", 1), origin, 200, owner)
	request("POST", dashboard, second, "", strings.Replace(base, "platform", "foreign", 1), origin, 200, other)
	var got struct {
		Items []struct {
			ID, Name, Owner, Source, Environment string
			LastObservedAt                       *int64
			Checks                               []struct{ State string }
		}
		Coverage struct {
			Fresh, ApplicableEnabled, Stale, Pending, Disabled, Unsupported int
			Ratio                                                           *float64
		}
	}
	data := run(read, true, "list")
	if json.Unmarshal([]byte(data), &got) != nil || len(got.Items) != 3 || strings.Contains(data, "foreign") {
		t.Fatal("wrong inventory boundary")
	}
	ids := map[string]bool{}
	for _, item := range got.Items {
		if item.ID == "" || ids[item.ID] || item.Owner != "platform" || item.Name != "api.example.invalid" {
			t.Fatal("wrong identity")
		}
		ids[item.ID] = true
		if item.Environment == "prod" && item.Source == "manual" {
			if item.LastObservedAt == nil || *item.LastObservedAt != now || len(item.Checks) != 5 || item.Checks[0].State != "fresh" {
				t.Fatal("lost check snapshot")
			}
		} else if len(item.Checks) != 0 || item.LastObservedAt != nil {
			t.Fatal("shared results between assets")
		}
	}
	c := got.Coverage
	if c.Fresh != 1 || c.ApplicableEnabled != 3 || c.Stale != 1 || c.Pending != 1 || c.Disabled != 1 || c.Unsupported != 1 || c.Ratio == nil || *c.Ratio != 1.0/3 {
		t.Fatal("wrong coverage")
	}
	if data := request("GET", dashboard, second, "", "", origin, 200, other); !strings.Contains(data, "foreign") || strings.Contains(data, "platform") {
		t.Fatal("cross-workspace read")
	}
	var asset, stage string
	for _, a := range got.Items {
		if a.Environment == "stage" {
			stage = a.ID
		}
		if a.Environment == "prod" && a.Source == "manual" {
			asset = a.ID
		}
	}
	checkObservations(t, request, owner, other, first, second, legacy, cli, url, asset, stage)
	// At capacity an existing source can still update without truncating coverage.
	seed(`INSERT INTO overline.security_assets(workspace,id,environment,source,source_id,kind,name,owner,checks)
        SELECT $1,'seed-'||i,'dev','seed',i::text,'service','fixture','qa','[]'::jsonb
        FROM generate_series(1,247) i`, owner)
	request("POST", path, "", write, strings.Replace(base, "node-7", "node-8", 1), "", 409)
	request("POST", path, "", write, strings.Replace(snap(now), "platform", "ops", 1), "", 200)
	if data := run(read, true, "list"); !strings.Contains(data, `"owner":"ops"`) || strings.Count(data, `"sourceId":`) != 250 {
		t.Fatal("quota blocked updates or read was truncated")
	}
	request("DELETE", keys+"/"+rid, first, "", "", origin, 204, owner)
	request("DELETE", keys+"/"+wid, first, "", "", origin, 204, owner)
	run(read, false, "list")
	request("POST", path, "", write, base, "", 401)
}
