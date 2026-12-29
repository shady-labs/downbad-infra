package features

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardRuleEdits(t *testing.T) {
	pool := connect(t)
	slug := tenant(t, pool, false)
	other := tenant(t, pool, false)
	t.Setenv("VERCEL_ENV", "")
	t.Setenv("OVERLINE_APP_ORIGIN", "https://pilot.example.invalid")
	t.Setenv("BREVO_API_KEY", "fixture-key")
	t.Setenv("BREVO_SENDER_EMAIL", "sender@example.invalid")
	call := func(workspace, method, path, body string, status int) object {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if strings.HasPrefix(path, "/v1/") {
			ServeDashboardWebhooks(w, r, pool, workspace)
		} else {
			ServeEmailAlerts(w, r, pool, workspace)
		}
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d, %s", method, path, w.Code, status, w.Body.String())
		}
		var obj object
		if err := json.Unmarshal(w.Body.Bytes(), &obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(t.Context(), sql, append([]any{slug}, args...)...); e != nil {
			t.Fatal(e)
		}
	}
	first, second := uuid(), uuid()
	exec("INSERT INTO overline.email_recipients(workspace,id,email,verified,created) VALUES ($1,$2,'a@example.invalid',true,1),($1,$3,'b@example.invalid',true,2)", first, second)
	const mail = "/app/api/email-alerts"
	const hooks = "/v1/webhooks"
	for _, email := range []bool{true, false} {
		collection, entry, rows := hooks, hooks, "items"
		create := `{"name":"Original","event":"both","monitorId":null,"url":"https://example.org/alert"}`
		if email {
			collection, entry, rows = mail, mail+"/rules", "rules"
			create = fmt.Sprintf(`{"name":"Original","source":"servers","targetId":"","recipientIds":[%q],"settings":{"offline":true,"cpu":75,"memory":0,"disk":0,"checks":true,"containers":false,"recovery":true,"sustain":1,"cooldown":5}}`, first)
		}
		get := func() object {
			t.Helper()
			items := call(slug, "GET", collection, "", 200)[rows].([]any)
			if len(items) != 1 {
				t.Fatal("expected one alert", len(items))
			}
			return items[0].(object)
		}
		item := call(slug, "POST", entry, create, map[bool]int{true: 200, false: 201}[email])
		id := item["id"].(string)
		path := entry + "/" + id
		build := func(name string) string {
			return fmt.Sprintf(`{"expectedVersion":%q,`, get()["version"]) + strings.Replace(create[1:], "Original", name, 1)
		}
		stale := build("Stale")
		call(slug, "PATCH", path, `{"enabled":false}`, 200)
		call(slug, "PATCH", path, stale, 409)
		edit := build("Changed")
		call(other, "PATCH", path, edit, 404)
		if email {
			invalid := strings.Replace(edit, first, first+`","`+uuid(), 1)
			call(slug, "PATCH", path, invalid, 404)
			if get()["name"] != "Original" {
				t.Fatal("partial edit")
			}
			exec(`INSERT INTO overline.email_outbox(workspace,id,recipient,rule,event,due,created,state) VALUES($1,'prior',$2,$3,'test',1,1,'queued')`, first, id)
			edit = strings.Replace(edit, first, second, 1)
			call(slug, "PATCH", path, edit, 409)
			exec("UPDATE overline.email_outbox SET state='accepted' WHERE workspace=$1")
		} else {
			if res := invoke(t.Context(), pool, slug, "PATCH", "/webhooks/"+id, edit); res.Code != 404 {
				t.Fatal("bearer edit allowed")
			}
			call(slug, "POST", path+"/test", "{}", 202)
			call(slug, "PATCH", path, edit, 409)
			exec("UPDATE overline.outbox SET state='cancelled' WHERE workspace=$1")
		}
		call(slug, "PATCH", path, edit, 200)
		call(slug, "PATCH", path, edit, 409)
		if current := get(); current["enabled"] != false || current["id"] != id || current["name"] != "Changed" {
			t.Fatal("edit lost paused state or identity")
		}
		if email {
			if len(call(slug, "GET", mail, "", 200)["deliveries"].([]any)) != 1 {
				t.Fatal("removed target lost delivery history")
			}
			if get()["recipientIds"].([]any)[0] != second {
				t.Fatal("recipient not updated")
			}
			create = strings.Replace(create, first, second, 1)
		}
		call(slug, "PATCH", path, `{"enabled":true}`, 200)
		call(slug, "PATCH", path, build("Active"), 200)
		if email {
			exec("INSERT INTO overline.email_state(workspace,rule,resource,state) VALUES($1,$2,'server','{}')", id)
			timing := strings.NewReplacer(`"cooldown":5`, `"cooldown":3`, `"recovery":true`, `"recovery":false`, `"sustain":1`, `"sustain":2`).Replace(build("Active"))
			call(slug, "PATCH", path, timing, 200)
			incident := func(want bool) {
				t.Helper()
				var active bool
				if err := pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM overline.email_state WHERE workspace=$1 AND rule=$2)", slug, id).Scan(&active); err != nil || active != want {
					t.Fatalf("incident active %t, want %t: %v", active, want, err)
				}
			}
			incident(true)
			call(slug, "PATCH", path, strings.Replace(build("New threshold"), `"cpu":75`, `"cpu":80`, 1), 200)
			incident(false)
		}
		if get()["enabled"] != true {
			t.Fatal("enabled edit lost delivery")
		}
	}
}
