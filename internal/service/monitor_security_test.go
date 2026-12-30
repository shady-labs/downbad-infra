package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func checkMonitorSecurity(f developerFixture, workspace, foreign, session, other, visit, key string) {
	f.t.Helper()
	const origin = "http://localhost:3000"
	const endpoint = "/app/api/monitor-security"
	monitor, asset := uuid.NewString(), uuid.NewString()
	f.exec(`INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due,website_enabled,website_revision)
 VALUES($1,$2,'Checkout','http','https://checkout.example.invalid/',120,8,500,2,false,0,123456,true,$3)`, workspace, monitor, asset)
	defer f.exec("DELETE FROM overline.monitors WHERE workspace=$1 AND id=$2", workspace, monitor)
	f.exec(`INSERT INTO overline.security_assets(workspace,id,environment,source,source_id,kind,name,owner,checks)
 VALUES($1,$2,'monitored','uptime:iad1',$3,'service','Checkout','ops',
 '[{"name":"dns-change","enabled":true,"supported":true,"freshForSeconds":300}]')`, workspace, asset, monitor+":"+asset)
	now := time.Now().UnixMilli()
	sample := func(offset int64, digest, outcome string) string {
		id := uuid.NewString()
		f.exec(`INSERT INTO overline.security_observations(workspace,id,asset_id,writer_id,version,event_id,rule,rule_version,observed_at,received_at,outcome,evidence_ref,expires_at)
 VALUES($1,$2,$3,'uptime',1,$2,'dns-change','website-v1',$4,$4,$5,gen_random_uuid(),$4::bigint+300000)`, workspace, id, asset, now+offset, outcome)
		f.exec(`INSERT INTO overline.website_observations(workspace,observation_id,facts,fingerprint)
 VALUES($1,$2,jsonb_build_object('changed',$3::boolean),$4)`, workspace, id, outcome == "fail", strings.Repeat(digest, 64))
		return id
	}
	first := sample(-2000, "a", "pass")

	disable := fmt.Sprintf(`{"monitorId":%q,"enabled":false}`, monitor)
	f.request("POST", endpoint, "", "", disable, origin, 401, workspace)
	f.request("POST", endpoint, "", key, disable, origin, 401, workspace)
	f.request("POST", endpoint, session, key, disable, origin, 403, workspace)
	f.request("POST", endpoint, session, "", disable, origin, 403)
	f.request("POST", endpoint, session, "", disable, origin, 403, foreign)
	f.request("POST", endpoint, other, "", disable, origin, 404, foreign)
	f.request("POST", "/admin/workspace/"+visit+"/api/monitor-security", other, "", disable, origin, 404)
	f.request("POST", endpoint, session, "", disable, "https://wrong.invalid", 403, workspace)
	for _, invalid := range []string{`{"monitorId":"bad","enabled":true}`, strings.Replace(disable, "false", `"false"`, 1), strings.Replace(disable, "}", `,"extra":true}`, 1)} {
		f.request("POST", endpoint, session, "", invalid, origin, 400, workspace)
	}

	// The worker owns this source. A member may review it but never mint a writer.
	writer := fmt.Sprintf(`{"name":"reporter","scopes":["observations:write"],"observationAssetId":%q,"expiresInDays":1}`, asset)
	f.request("POST", "/app/api/developers", session, "", writer, origin, 404, workspace)
	visible := func(want bool) {
		f.t.Helper()
		inventory := f.request("GET", "/app/api/assets", session, "", "", origin, 200, workspace)
		if strings.Contains(inventory, asset) != want {
			f.t.Fatalf("monitor asset visibility, want %t", want)
		}
	}
	visible(true)
	f.request("POST", endpoint, session, "", disable, origin, 200, workspace)
	visible(false)
	approve := func(id string, revision, status int) {
		f.t.Helper()
		body := fmt.Sprintf(`{"assetId":%q,"environment":"monitored","category":"exposure","rule":"dns-change","observationId":%q,"revision":%d}`, asset, id, revision)
		f.request("POST", "/app/api/baselines", session, "", body, origin, status, workspace)
	}
	approve(first, 0, 409)
	f.request("POST", endpoint, session, "", strings.Replace(disable, "false", "true", 1), origin, 200, workspace)
	visible(true)
	approve(first, 0, 201)
	changed := sample(-1000, "b", "fail")
	approve(changed, 1, 201)
	sample(0, "b", "pass")
	query := "/app/api/baselines?assetId=" + asset + "&environment=monitored&rule=dns-change"
	report := f.request("GET", query, session, "", "", origin, 200, workspace)
	if !strings.Contains(report, `"state":"matched"`) || !strings.Contains(report, `"differences":[]`) {
		f.t.Fatal("approved DNS change reported drift on the next matching sample")
	}
}
