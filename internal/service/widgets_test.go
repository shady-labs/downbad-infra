package service

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Exercise widgets through the full router as two signed-in users, an admin
// visit, both bearer credentials and an anonymous embed.
func checkWidgets(f developerFixture, owner, other, first, second, legacy, key, visit string) {
	t := f.t
	t.Helper()
	const origin = "http://localhost:3000"
	const path = "/app/api/widgets"
	request, exec := f.request, f.exec
	local, spare, foreign := uuid.NewString(), uuid.NewString(), uuid.NewString()
	reported := func(age int64) string {
		return fmt.Sprintf(`[{"time":%d,"cpu":37,"memory":1000,"memoryUsed":500,"disk":100,"diskUsed":20,"rx":8000,"tx":4000,"hostname":"legion-host",`+
			`"os":"darwin","arch":"arm64","cores":10,"kernel":"Darwin 27.2.0","uptime":86400,"services":{"docker":true}}]`, time.Now().UnixMilli()-age)
	}
	const seed = "INSERT INTO overline.servers(workspace,id,name,token_hash,created,history) VALUES($1,$2,'legion-host',$3,1,$4::jsonb)"
	exec(seed, owner, local, uuid.NewString(), reported(5_000))
	exec(seed, owner, spare, uuid.NewString(), reported(5_000))
	exec(seed, other, foreign, uuid.NewString(), reported(5_000))
	defer exec("DELETE FROM overline.servers WHERE workspace IN ($1,$2) AND id IN ($3,$4,$5)", owner, other, local, spare, foreign)
	defer exec("DELETE FROM overline.server_widgets WHERE workspace IN ($1,$2)", owner, other)

	type widget struct {
		ID, ServerID, Name, Range, Version string
		Metrics, Origins                   []string
		AnySite, Enabled, Specs            bool
		Created, Updated                   int64
	}
	parse := func(raw string) widget {
		t.Helper()
		var w widget
		var fields map[string]any
		if json.Unmarshal([]byte(raw), &w) != nil || json.Unmarshal([]byte(raw), &fields) != nil || len(fields) != 12 {
			t.Fatalf("unexpected widget %s", raw)
		}
		return w
	}
	list := func(session string, want int, from string, expected ...string) string {
		t.Helper()
		raw := request("GET", path, session, "", "", from, 200, expected...)
		var got struct{ Items []json.RawMessage }
		if json.Unmarshal([]byte(raw), &got) != nil || got.Items == nil || len(got.Items) != want {
			t.Fatalf("unexpected widget list %s, want %d", raw, want)
		}
		return raw
	}
	body := func(server, extra string) string {
		return fmt.Sprintf(`{"serverId":%q,"name":"My laptop","metrics":["cpu","network"],"range":"1h","anySite":false,"origins":["https://muktanshu.xyz","http://localhost:4321"],"enabled":true%s}`, server, extra)
	}
	edit := func(version, extra string) string {
		return fmt.Sprintf(`{"version":%q,"name":"Legion","metrics":["memory","disk"],"range":"7d","anySite":true,"origins":[],"enabled":true%s}`, version, extra)
	}
	public := func(id string, status int) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		r := httptest.NewRequest("GET", "/widget/"+id+"/data", nil)
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("public widget %d want %d: %s", w.Code, status, w.Body)
		}
		var data map[string]any
		if status == 200 {
			if json.Unmarshal(w.Body.Bytes(), &data) != nil {
				t.Fatal("public widget is not JSON")
			}
			for _, leak := range []string{local, owner, "legion-host", "hostname", "serverId", "workspace", "agent", "kernel", "Darwin 27", "uptime", "services", "docker"} {
				if strings.Contains(w.Body.String(), leak) {
					t.Fatalf("public widget leaked %q", leak)
				}
			}
		} else if w.Body.String() != "{\"error\":\"Resource not found.\"}\n" {
			t.Fatalf("public 404 carried detail: %s", w.Body)
		}
		return w, data
	}

	// Signed-in dashboard only.
	list(first, 0, origin, owner)
	list(first, 0, "")
	request("GET", path, "", "", "", "", 401)
	request("GET", path, "", legacy, "", "", 401)
	request("GET", path, first, key, "", origin, 403, owner)
	request("GET", path, first, "", "", origin, 403, other)
	request("POST", path, first, "", body(local, ""), "https://bad.example", 403, owner)
	request("GET", "/v1/widgets", "", legacy, "", "", 404)
	request("POST", "/v1/widgets", "", legacy, body(local, ""), "", 404)
	request("GET", "/v1/widgets", "", key, "", "", 403)

	// Validation and the server must belong to the current workspace.
	request("POST", path, first, "", body(foreign, ""), origin, 404, owner)
	request("POST", path, first, "", body(uuid.NewString(), ""), origin, 404, owner)
	for _, raw := range []string{
		"{}", "[]", body("", ""),
		strings.Replace(body(local, ""), `"My laptop"`, `""`, 1),
		strings.Replace(body(local, ""), `"My laptop"`, `"`+strings.Repeat("x", 41)+`"`, 1),
		strings.Replace(body(local, ""), `["cpu","network"]`, `[]`, 1),
		strings.Replace(body(local, ""), `["cpu","network"]`, `["cpu","cpu"]`, 1),
		strings.Replace(body(local, ""), `["cpu","network"]`, `["gpu"]`, 1),
		strings.Replace(body(local, ""), `"1h"`, `"30d"`, 1),
		strings.Replace(body(local, ""), `"anySite":false`, `"anySite":"false"`, 1),
		strings.Replace(body(local, ""), `"https://muktanshu.xyz"`, `"https://muktanshu.xyz/"`, 1),
		strings.Replace(body(local, ""), `"https://muktanshu.xyz"`, `"https://Muktanshu.xyz"`, 1),
		strings.Replace(body(local, ""), `"http://localhost:4321"`, `"http://example.com"`, 1),
		strings.Replace(body(local, ""), `"enabled":true`, `"enabled":1`, 1),
		body(local, `,"specs":"true"`),
		body(local, `,"specs":null`),
	} {
		if raw := request("POST", path, first, "", raw, origin, 400, owner); !strings.Contains(raw, `"error":`) {
			t.Fatal("validation error must use the JSON error shape")
		}
	}
	list(first, 0, origin, owner)

	created := parse(request("POST", path, first, "", body(local, ""), origin, 201, owner))
	if !regexp.MustCompile(`^[a-z2-7]{26}$`).MatchString(created.ID) || created.ServerID != local || created.Name != "My laptop" ||
		created.Range != "1h" || len(created.Metrics) != 2 || len(created.Origins) != 2 || created.AnySite || !created.Enabled ||
		created.Version == "" || created.Created == 0 || created.Created != created.Updated || created.Specs {
		t.Fatalf("unexpected created widget %+v", created)
	}
	item := "/app/api/widgets/" + created.ID
	if !strings.Contains(list(first, 1, origin, owner), created.ID) {
		t.Fatal("created widget missing from list")
	}

	// Public data: only the chosen metrics, cached no longer than 30 s.
	w, data := public(created.ID, 200)
	if cache := w.Header().Get("Cache-Control"); cache != "public, max-age=30" && cache != "public, max-age=29" {
		t.Fatalf("unexpected cache header %q", cache)
	}
	if len(w.Result().Cookies()) != 0 || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatal("public widget must be cookie-free JSON")
	}
	if len(data) != 8 || data["specs"] != nil || data["name"] != "My laptop" || data["range"] != "1h" || data["anySite"] != false || len(data["origins"].([]any)) != 2 {
		t.Fatalf("unexpected public widget %v", data)
	}
	current := data["current"].(map[string]any)
	if current["cpu"] != 37.0 || current["rx"] != 8.0 || current["tx"] != 4.0 || current["memory"] != nil || current["disk"] != nil {
		t.Fatalf("unexpected current reading %v", current)
	}
	if history := data["history"].(map[string]any); history["width"] != 120000.0 || history["slots"] != 30.0 || history["items"] == nil {
		t.Fatalf("unexpected history %v", history)
	}

	// Another workspace can neither read nor change it.
	list(second, 0, origin, other)
	request("PATCH", item, second, "", edit(created.Version, ""), origin, 404, other)
	request("DELETE", item, second, "", "", origin, 404, other)
	adminPath := "/admin/workspace/" + visit + "/api/widgets"
	if raw := request("GET", adminPath, first, "", "", origin, 200); strings.Contains(raw, created.ID) {
		t.Fatal("visit escaped workspace")
	}
	request("PATCH", adminPath+"/"+created.ID, first, "", edit(created.Version, ""), origin, 404)
	request("POST", adminPath, first, "", body(local, ""), origin, 404)
	visited := parse(request("POST", adminPath, first, "", body(foreign, ""), origin, 201))
	list(second, 1, origin, other)
	request("DELETE", adminPath+"/"+visited.ID, first, "", "", origin, 204)
	list(second, 0, origin, other)

	// Edits replace every editable field and need the displayed version.
	request("PATCH", item, first, "", edit("not-the-version", ""), origin, 409, owner)
	request("PATCH", item, first, "", `{"name":"Legion"}`, origin, 400, owner)
	request("PATCH", item, first, "", strings.Replace(edit(created.Version, ""), `"7d"`, `"2d"`, 1), origin, 400, owner)
	request("PATCH", "/app/api/widgets/"+strings.ToUpper(created.ID), first, "", edit(created.Version, ""), origin, 404, owner)
	updated := parse(request("PATCH", item, first, "", edit(created.Version, `,"serverId":"`+spare+`"`), origin, 200, owner))
	if updated.Version == created.Version || updated.ServerID != local || updated.Name != "Legion" || updated.Range != "7d" ||
		!updated.AnySite || len(updated.Origins) != 0 || updated.Metrics[0] != "memory" || updated.Created != created.Created {
		t.Fatalf("unexpected edit %+v", updated)
	}
	request("PATCH", item, first, "", edit(created.Version, ""), origin, 409, owner)
	_, data = public(created.ID, 200)
	current = data["current"].(map[string]any)
	if current["memory"] != 50.0 || current["disk"] != 20.0 || current["cpu"] != nil || current["rx"] != nil || current["tx"] != nil || data["range"] != "7d" {
		t.Fatalf("edit did not change the public metrics %v", data)
	}

	// Machine specs are opt-in. An edit without specs keeps the stored choice.
	request("PATCH", item, first, "", edit(updated.Version, `,"specs":1`), origin, 400, owner)
	updated = parse(request("PATCH", item, first, "", edit(updated.Version, `,"specs":true`), origin, 200, owner))
	if !updated.Specs {
		t.Fatal("PATCH did not turn specs on")
	}
	updated = parse(request("PATCH", item, first, "", edit(updated.Version, ""), origin, 200, owner))
	if !updated.Specs {
		t.Fatal("PATCH without specs cleared it")
	}
	specsOf := func() map[string]any {
		t.Helper()
		_, data := public(created.ID, 200)
		specs, _ := data["specs"].(map[string]any)
		return specs
	}
	if specs := specsOf(); len(specs) != 5 || specs["os"] != "darwin" || specs["arch"] != "arm64" || specs["cores"] != 10.0 ||
		specs["memory"] != 1000.0 || specs["disk"] != 100.0 {
		t.Fatalf("unexpected specs %v", specs)
	}
	updated = parse(request("PATCH", item, first, "", edit(updated.Version, `,"specs":false`), origin, 200, owner))
	if updated.Specs || specsOf() != nil {
		t.Fatal("specs off must publish null")
	}
	withSpecs := parse(request("POST", path, first, "", body(local, `,"specs":true`), origin, 201, owner))
	if !withSpecs.Specs {
		t.Fatal("POST did not store specs")
	}
	request("DELETE", "/app/api/widgets/"+withSpecs.ID, first, "", "", origin, 204, owner)
	updated = parse(request("PATCH", item, first, "", edit(updated.Version, `,"specs":true`), origin, 200, owner))

	// A report older than the stale cutoff is blank.
	exec("UPDATE overline.servers SET history=$3::jsonb WHERE workspace=$1 AND id=$2", owner, local, reported(91_000))
	w, data = public(created.ID, 200)
	if data["current"] != nil || w.Header().Get("Cache-Control") != "public, max-age=30" {
		t.Fatalf("stale current must be null: %v", data)
	}
	if specs, _ := data["specs"].(map[string]any); specs["cores"] != 10.0 {
		t.Fatalf("specs must survive a stale report: %v", data)
	}
	// A report without spec fields publishes nulls.
	exec("UPDATE overline.servers SET history=$3::jsonb WHERE workspace=$1 AND id=$2", owner, local,
		fmt.Sprintf(`[{"time":%d,"cpu":1,"kernel":"x"}]`, time.Now().UnixMilli()))
	_, data = public(created.ID, 200)
	if specs, _ := data["specs"].(map[string]any); len(specs) != 5 || specs["os"] != nil || specs["arch"] != nil || specs["cores"] != nil || specs["memory"] != nil || specs["disk"] != nil {
		t.Fatalf("missing spec fields must be null: %v", data)
	}

	// Disabled, guessed, malformed, deleted and removed-server IDs are 404.
	updated = parse(request("PATCH", item, first, "", strings.Replace(edit(updated.Version, ""), `"enabled":true`, `"enabled":false`, 1), origin, 200, owner))
	public(created.ID, 404)
	updated = parse(request("PATCH", item, first, "", edit(updated.Version, ""), origin, 200, owner))
	public(created.ID, 200)
	for _, id := range []string{strings.Repeat("a", 26), created.ID[:25], strings.ToUpper(created.ID), created.ID + "a", local, "../" + created.ID} {
		public(id, 404)
	}
	other1 := parse(request("POST", path, first, "", body(spare, ""), origin, 201, owner))
	request("DELETE", "/app/api/servers/"+spare, first, "", "", origin, 204, owner)
	public(other1.ID, 404)
	list(first, 1, origin, owner)

	// Bearer reads, MCP and public status snapshots gain no widget fields.
	for _, raw := range []string{
		request("GET", "/v1/servers", "", legacy, "", "", 200),
		request("GET", "/app/api/servers", first, "", "", origin, 200, owner),
		request("POST", "/mcp", "", key, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "", 200),
		request("GET", "/openapi.json", "", "", "", "", 200),
	} {
		if strings.Contains(raw, created.ID) || strings.Contains(strings.ToLower(raw), "widget") {
			t.Fatal("widget leaked to another surface")
		}
	}

	// The cap is 20 per workspace.
	for range 19 {
		request("POST", path, first, "", body(local, ""), origin, 201, owner)
	}
	if raw := request("POST", path, first, "", body(local, ""), origin, 400, owner); !strings.Contains(raw, "20 widgets") {
		t.Fatal("cap message")
	}
	list(first, 20, origin, owner)
	request("POST", path, second, "", body(foreign, ""), origin, 201, other)
	exec("DELETE FROM overline.server_widgets WHERE workspace=$1 AND id<>$2", owner, created.ID)

	request("DELETE", item, first, "", "", origin, 204, owner)
	request("DELETE", item, first, "", "", origin, 404, owner)
	public(created.ID, 404)
	list(first, 0, origin, owner)
}
