package service

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func checkFindings(t *testing.T, request assistantRequest, seed func(string, ...any), workspace, foreign, session, other, visit, legacy, cli, url string) {
	t.Helper()
	const origin = "http://localhost:3000"
	const keys = "/app/api/developers"
	const dashboard = "/app/api/findings"
	const api = "/v1/findings"
	const hostname = "shop.example.invalid"
	monitor := uuid.NewString()
	seed(`INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due,state,checked)
          VALUES($1,$2,$3,'http','https://shop.example.invalid',120,8,500,2,false,0,123456,'up',$4)`, workspace, monitor, hostname, time.Now().UnixMilli())
	defer seed("DELETE FROM overline.monitors WHERE workspace=$1 AND id=$2", workspace, monitor)
	const asset = `{"kind":"domain","source":"site","sourceId":"shop","environment":"prod","owner":"ops","name":"shop.example.invalid","checks":[{"name":"certificate-expiry","enabled":true,"supported":true,"freshForSeconds":60},{"name":"dns","enabled":true,"supported":true,"freshForSeconds":60}]}`
	var a struct{ ID string }
	if json.Unmarshal([]byte(request("POST", "/app/api/assets", session, "", asset, origin, 200, workspace)), &a) != nil || a.ID == "" {
		t.Fatal("missing fixture asset")
	}

	type grant struct {
		Token string
		Key   struct{ ID string }
	}
	issue := func(scope, binding string) grant {
		t.Helper()
		var g grant
		raw := request("POST", keys, session, "", fmt.Sprintf(`{"name":"finding test","scopes":[%q],"expiresInDays":1%s}`, scope, binding), origin, 201, workspace)
		if json.Unmarshal([]byte(raw), &g) != nil || g.Token == "" {
			t.Fatal("key issuance")
		}
		return g
	}
	read, write := issue("findings:read", ""), issue("findings:write", "")
	source := issue("observations:write", fmt.Sprintf(`,"observationAssetId":%q`, a.ID))
	run := func(g grant, want bool, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), cli, append([]string{"--json", "findings"}, args...)...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "DOWNBAD_URL=" + url, "DOWNBAD_TOKEN=" + g.Token}
		out, err := cmd.CombinedOutput()
		if (err == nil) != want || strings.Contains(string(out), g.Token) {
			t.Fatal("unexpected findings CLI result", args[0])
		}
		return string(out)
	}
	request("GET", api, "", "", "", "", 401)
	request("GET", api, "", legacy, "", "", 404)
	request("GET", api, "", source.Token, "", "", 403)
	request("GET", api, "", read.Token, "", "", 403, foreign)
	request("GET", dashboard, session, "", "", origin, 403)
	request("GET", dashboard, session, read.Token, "", origin, 403, workspace)
	request("GET", "/admin/workspace/"+visit+"/api/findings", other, "", "", origin, 404)
	run(write, false, "list")
	now := time.Now().UnixMilli()
	ref := uuid.NewString()
	event := func(name, outcome string, at, expiry int64) string {
		extra := fmt.Sprintf(`"evidenceRef":%q,"expiresAt":%d`, ref, expiry)
		if outcome == "gap" {
			extra = `"gapReason":"timeout"`
		}
		return fmt.Sprintf(`{"version":1,"eventId":%q,"assetId":%q,"rule":"certificate-expiry","ruleVersion":"v1","observedAt":%d,"outcome":%q,%s}`, name, a.ID, at, outcome, extra)
	}
	record := func(body string, code int) {
		t.Helper()
		request("POST", "/v1/observations", "", source.Token, body, "", code)
	}
	record(event("first", "fail", now-120000, now+60000), 201)
	fail := event("repeat", "fail", now-110000, now+60000)
	record(fail, 201)
	record(fail, 200)
	type finding struct {
		ID, AssetID, AssetName, Rule, RuleVersion, Owner, Source, Severity, Guidance, Status, EvidenceRef, ExceptionReason, VerificationID string
		FirstSeen, LastSeen, VerifiedAt, Revision                                                                                          int64
		History                                                                                                                            []struct{ Action, Reason, Actor, ObservationID string }
	}
	var page struct{ Items []finding }
	if json.Unmarshal([]byte(run(read, true, "list")), &page) != nil || len(page.Items) != 1 {
		t.Fatal("duplicate or missing finding")
	}
	f := page.Items[0]
	if f.AssetID != a.ID || f.AssetName != hostname || f.FirstSeen != now-120000 || f.LastSeen != now-110000 || f.RuleVersion != "v1" || f.EvidenceRef != ref || f.Severity != "high" || !strings.Contains(f.Guidance, "renew") || f.Owner != "ops" || f.Source != "site" || f.Status != "open" {
		t.Fatal("missing certificate context")
	}
	id := f.ID
	path := api + "/" + id
	detail := func(status string) finding {
		t.Helper()
		var current finding
		if json.Unmarshal([]byte(request("GET", path, "", read.Token, "", "", 200)), &current) != nil || current.ID != id || current.Status != status {
			t.Fatal("expected", status, "got", current.Status)
		}
		return current
	}
	const ack = `{"action":"acknowledge"}`
	request("GET", dashboard+"/"+id, other, "", "", origin, 404, foreign)
	request("PATCH", dashboard+"/"+id, other, "", ack, origin, 404, foreign)
	request("PATCH", path, "", read.Token, ack, "", 403)
	request("PATCH", path, "", write.Token, `{"action":"resolve"}`, "", 400)
	request("PATCH", path, "", write.Token, `{"action":"except","reason":"defer","expiresAt":1}`, "", 400)
	run(read, false, "acknowledge", id)
	run(write, true, "acknowledge", id)
	run(write, true, "acknowledge", id)
	run(write, true, "assign", id, "--owner", "web")
	record(event("again", "fail", now-100000, now+60000), 201)
	if got := detail("acknowledged"); got.Owner != "web" || len(got.History) != 3 {
		t.Fatal("lost assignment or repeated acknowledgement")
	}
	deadline := time.Now().Add(1 * time.Hour).UTC().Format(time.RFC3339)
	run(write, true, "except", id, "--reason", "renewal scheduled", "--until", deadline)
	if detail("excepted").ExceptionReason != "renewal scheduled" {
		t.Fatal("missing exception")
	}
	until := time.Now().Add(time.Minute)
	body := fmt.Sprintf(`{"action":"except","reason":"temporary","expiresAt":%d}`, until.UnixMilli())
	request("PATCH", dashboard+"/"+id, session, "", body, origin, 200, workspace)
	if detail("excepted").ExceptionReason != "temporary" {
		t.Fatal("missing replacement exception")
	}
	// Age just this fixture, keeping the history and current deadline in sync.
	seed(`WITH aged AS (
	    UPDATE overline.security_findings SET exception_until=exception_until-$3::bigint
	    WHERE workspace=$1 AND id=$2 AND status='excepted' RETURNING workspace,id
	)
	UPDATE overline.security_finding_history h
	SET created=created-$3::bigint,exception_until=exception_until-$3::bigint
	FROM aged WHERE h.workspace=aged.workspace AND h.finding_id=aged.id`, workspace, id, (2 * time.Minute).Milliseconds())
	if got := detail("open"); got.ExceptionReason != "" || got.History[0].Action != "exceptionExpired" {
		t.Fatal("exception did not expire")
	}

	record(event("stale", "pass", now-90000, now+60000), 201)
	record(event("expired", "pass", now-9000, now-8000), 201)
	record(event("gap", "gap", now-5000, 0), 201)
	record(event("delayed", "pass", now-6000, now+60000), 201)
	detail("open")
	record(event("recovery", "pass", now-4000, now+60000), 201)
	got := detail("resolved")
	if got.VerifiedAt != now-4000 || got.VerificationID == "" || got.History[0].Action != "resolved" {
		t.Fatal("missing recovery proof")
	}
	record(event("confirmed", "pass", now-3500, now+60000), 201)
	record(event("delayed-failure", "fail", now-3700, now+60000), 201)
	detail("resolved")
	record(event("recurrence", "fail", now-3000, now+60000), 201)
	if got := detail("open"); got.Owner != "web" || got.History[0].Action != "reopened" || got.VerificationID != "" {
		t.Fatal("recurrence lost history")
	}
	record(event("verified", "pass", now-2000, now+60000), 201)
	record(event("tie-gap", "gap", now-2000, 0), 201)
	detail("open")
	record(event("verified-again", "pass", now-1800, now+60000), 201)
	detail("resolved")
	run(write, true, "reopen", id)
	record(event("old-pass", "pass", now-1000, now+60000), 201)
	detail("open")
	if !strings.Contains(run(read, true, "inspect", id), "renewal scheduled") {
		t.Fatal("missing exception history")
	}
	record(strings.Replace(event("dns", "fail", now-1000, now+60000), "certificate-expiry", "dns", 1), 201)
	if json.Unmarshal([]byte(run(read, true, "list")), &page) != nil || len(page.Items) != 2 {
		t.Fatal("different rules were grouped together")
	}
	if json.Unmarshal([]byte(run(read, true, "list", "--after", page.Items[0].ID)), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != id {
		t.Fatal("inconsistent inbox cursor")
	}
	if data := request("GET", "/app/api/monitors", session, "", "", origin, 200, workspace); !strings.Contains(data, hostname) || !strings.Contains(data, `"status":"up"`) {
		t.Fatal("certificate finding changed uptime")
	}
	for _, g := range []grant{source, read, write} {
		request("DELETE", keys+"/"+g.Key.ID, session, "", "", origin, 204, workspace)
	}
	run(read, false, "list")
	run(write, false, "reopen", id)
}
