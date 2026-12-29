package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func checkAgentUpdates(t *testing.T, router http.Handler, request assistantRequest, exec func(string, ...any), owner, other, first, second, legacy string) {
	t.Helper()
	const origin = "http://localhost:3000"
	const servers = "/app/api/servers"
	const helper = "/v1/agent/updates"
	const reporter = "/v1/agent/report"
	const sample = `{"os":"linux","kernel":"6","arch":"amd64","cores":8,"uptime":1234,"cpu":40,"memory":9000,"memoryUsed":500,"disk":1024,"diskUsed":60,"rx":1,"tx":1}`
	const state = `{"managed":true,"kind":"linux","state":"current","latest":"v1.4.0","checkedAt":123}`
	const settings = `{"automatic":false,"pin":"v1.4.0","windowUTC":"23:59-00:04"}`
	const check = `{"check":true}`
	var machine struct{ ID, Token string }
	raw := request("POST", servers, first, "", `{"name":"Lifecycle"}`, origin, 201, owner)
	if json.Unmarshal([]byte(raw), &machine) != nil || machine.ID == "" || machine.Token == "" {
		t.Fatal("missing host credentials")
	}
	host := servers + "/" + machine.ID
	updates := host + "/updates"
	token := machine.Token
	read := func() map[string]any {
		t.Helper()
		var got map[string]any
		raw := request("GET", helper, "", token, "", "", 200)
		if json.Unmarshal([]byte(raw), &got) != nil || len(got) != 6 {
			t.Fatal("unexpected host response")
		}
		return got
	}
	initial := read()
	if initial["version"] != "" || initial["reportedAt"] != float64(0) || initial["automatic"] != true || initial["windowUTC"] != "" || initial["pin"] != "" || initial["checkId"] != float64(0) {
		t.Fatal("unexpected policy defaults")
	}
	request("GET", helper, first, "", "", origin, 401)
	request("GET", helper, "", legacy, "", "", 401)
	request("POST", helper, "", legacy, state, "", 401)
	request("POST", updates, first, "", check, origin, 409, owner)
	request("POST", helper, "", token, settings, "", 400)
	request("POST", helper, "", token, state, "", 204)
	request("POST", updates, first, "", settings, origin, 409, owner)
	if read()["reportedAt"] != float64(0) {
		t.Fatal("helper fabricated a report")
	}
	hint := host + "/uptime-hint"
	request("GET", hint, second, "", "", origin, 404, other)
	request("GET", hint, first, "", "", origin, 403, other)
	request("GET", "/v1/servers/"+machine.ID+"/uptime-hint", "", legacy, "", "", 404)
	readIP := func() string {
		var data struct{ SuggestedIP string }
		if json.Unmarshal([]byte(request("GET", hint, first, "", "", origin, 200, owner)), &data) != nil {
			t.Fatal("invalid hint")
		}
		return data.SuggestedIP
	}
	if readIP() != "" {
		t.Fatal("hint before first report")
	}
	body := sample
	report := func(header string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", reporter, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Downbad-Agent", header)
		if status == 204 {
			req.Header.Set("X-Vercel-Forwarded-For", "8.8.8.8")
		} else {
			req.Header.Set("X-Vercel-Forwarded-For", "1.1.1.1")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if advertised := w.Header().Get("Pninefive-Interfaces"); (status == 204 && advertised != "1") || (status != 204 && advertised != "") {
			t.Fatalf("unexpected interface capability %q for status %d", advertised, w.Code)
		}
		if w.Code != status {
			t.Fatalf("agent report returned %d want %d", w.Code, status)
		}
	}
	t.Setenv("VERCEL", "1")
	report(`{"version":"v1.4.0","kind":"linux","secret":"fixture"}`, 400)
	if readIP() != "" {
		t.Fatal("invalid report stored IP")
	}
	report(`{"version":"v1.4.0","kind":"linux"}`, 204)
	if readIP() != "8.8.8.8" {
		t.Fatal("accepted report has no fresh hint")
	}
	report(`{"version":"v1.4.1","kind":"linux"}`, 429)
	if readIP() != "8.8.8.8" {
		t.Fatal("rejected report overwrote hint")
	}
	stale := `{"serverId":"` + machine.ID + `","expectedName":"Lifecycle","monitorTarget":"1.1.1.1:443","createOnly":true,"useReportIP":true}`
	request("POST", "/app/api/links", first, "", stale, origin, 409, owner)
	fresh := strings.Replace(stale, "1.1.1.1:443", "8.8.8.8:443", 1)
	var added struct {
		MonitorID string
		Created   bool
	}
	rawResult := request("POST", "/app/api/links", first, "", fresh, origin, 200, owner)
	if json.Unmarshal([]byte(rawResult), &added) != nil || !added.Created || added.MonitorID == "" {
		t.Fatal("fresh suggestion not linked")
	}
	assertName := func(want string) {
		t.Helper()
		var monitors struct {
			Items []struct{ ID, Name, Target string }
		}
		raw := request("GET", "/app/api/monitors", first, "", "", origin, 200, owner)
		if err := json.Unmarshal([]byte(raw), &monitors); err != nil {
			t.Fatal(err)
		}
		for _, m := range monitors.Items {
			if m.ID == added.MonitorID && m.Name == want && m.Target == "8.8.8.8:443" {
				return
			}
		}
		t.Fatal("wrong linked monitor name or target")
	}
	assertName("Lifecycle")
	request("PATCH", "/app/api/monitors/"+added.MonitorID, first, "", `{"name":"Custom label"}`, origin, 200, owner)
	reuse := `{"serverId":"` + machine.ID + `","expectedName":"Lifecycle","monitorTarget":"8.8.8.8:443"}`
	request("POST", "/app/api/links", first, "", reuse, origin, 200, owner)
	assertName("Custom label")
	request("DELETE", "/app/api/monitors/"+added.MonitorID, first, "", "", origin, 204, owner)
	latest := read()
	if latest["version"] != "v1.4.0" || latest["reportedAt"] == float64(0) {
		t.Fatal("incorrect latest accepted report")
	}
	request("POST", updates, second, "", settings, origin, 404, other)
	request("POST", updates, first, "", settings, origin, 403, other)
	request("POST", updates, first, "", settings, "https://bad.example", 403, owner)
	request("POST", "/v1/servers/"+machine.ID+"/updates", "", legacy, settings, "", 404)
	request("POST", updates, first, "", strings.Replace(settings, "v1.4.0", "v1.3.2", 1), origin, 409, owner)
	ack := request("POST", updates, first, "", check, origin, 200, owner)
	request("POST", updates, first, "", check, origin, 429, owner)
	request("POST", updates, first, "", settings, origin, 200, owner)
	got := read()
	if got["automatic"] != false || got["pin"] != "v1.4.0" || got["windowUTC"] != "23:59-00:04" || got["checkId"] == float64(0) {
		t.Fatal("policy not preserved")
	}
	var pending struct{ CheckID int64 }
	if json.Unmarshal([]byte(ack), &pending) != nil || float64(pending.CheckID) != got["checkId"] {
		t.Fatal("check id mismatch")
	}
	status := map[string]any{"kind": "linux", "state": "idle", "managed": false, "checkId": pending.CheckID}
	disabled, _ := json.Marshal(status)
	request("POST", helper, "", token, string(disabled), "", 204)
	request("POST", updates, first, "", check, origin, 409, owner)
	request("POST", helper, "", token, state, "", 204)
	if fresh := read(); fresh["checkId"] != got["checkId"] || fresh["reportedAt"] != latest["reportedAt"] || fresh["automatic"] != false {
		t.Fatal("helper changed policy or sample time")
	}
	inventory := request("GET", servers, first, "", "", origin, 200, owner)
	for _, field := range []string{`"updatePolicy"`, `"managed":true`, `"version":"v1.4.0"`, `"state":"current"`} {
		if !strings.Contains(inventory, field) {
			t.Fatalf("missing dashboard %s", field)
		}
	}
	public := request("GET", "/v1/servers", "", legacy, "", "", 200)
	if strings.Contains(public+inventory, "8.8.8.8") {
		t.Fatal("address exposed outside hint route")
	}
	exec("UPDATE overline.servers SET report_ip_at=report_ip_at-1 WHERE workspace=$1 AND id=$2", owner, machine.ID)
	if readIP() != "" {
		t.Fatal("hint belongs to a different sample")
	}
	for _, offset := range []int{60000, -91000} {
		// Keep history and hint in sync so only the freshness check can reject them.
		exec(`UPDATE overline.servers SET report_ip_at=stamp,history=jsonb_set(history,'{-1,time}',to_jsonb(stamp))
 FROM (SELECT (extract(epoch FROM now())*1000)::bigint + $3::bigint AS stamp) AS fixture
 WHERE workspace=$1 AND id=$2`, owner, machine.ID, offset)
		if readIP() != "" {
			t.Fatalf("exposed hint with timestamp offset %d ms", offset)
		}
	}
	request("POST", "/app/api/links", first, "", fresh, origin, 409, owner)
	if strings.Contains(public, `"updatePolicy"`) || strings.Contains(public, `"agent"`) {
		t.Fatal("workspace bearer received updater metadata")
	}
	ageSample := func() {
		exec("UPDATE overline.servers SET history=jsonb_set(history,'{-1,time}','1') WHERE workspace=$1 AND id=$2", owner, machine.ID)
	}
	ageSample()
	body = strings.TrimSuffix(sample, "}") + `,"interfaces":[{"slot":1,"state":"ok","rxBps":0,"txBps":512}]}`
	report(`{"version":"v1.6.0","kind":"linux"}`, 204)
	if !strings.Contains(request("GET", servers, first, "", "", origin, 200, owner), `"txBps":512`) {
		t.Fatal("missing dashboard throughput")
	}
	if strings.Contains(request("GET", "/v1/servers", "", legacy, "", "", 200), `"interfaces"`) {
		t.Fatal("bearer received adapter detail")
	}
	ageSample()
	request("POST", reporter, "", token, sample, "", 204)
	if readIP() != "" {
		t.Fatal("reused old IP")
	}
	if read()["version"] != "" {
		t.Fatal("legacy report reused previous version")
	}
	inventory = request("GET", servers, first, "", "", origin, 200, owner)
	if strings.Contains(inventory, `"interfaces"`) || !strings.Contains(inventory, `"rx":1`) {
		t.Fatal("legacy report retained slot detail or lost aggregate")
	}
	request("DELETE", host, first, "", "", origin, 204, owner)
	request("GET", helper, "", token, "", "", 401)
	request("POST", helper, "", token, state, "", 401)
}
