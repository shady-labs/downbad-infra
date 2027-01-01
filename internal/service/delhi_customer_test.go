package service

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shady-labs/cockblock-api/internal/monitorapi"
)

func checkDelhiCustomer(f developerFixture, owner, other, first, second, legacy, key, visit string) {
	f.t.Helper()
	f.t.Setenv("P95_COMMUNITY_CUSTOMER_BETA", "")
	const origin = "http://localhost:3000"
	const monitors = "/app/api/monitors"
	const optIn = "/app/api/community-opt-in"
	const target = "https://example.com/health"
	const enable = `{"enabled":true}`
	const disable = `{"enabled":false}`
	const selectDelhi = `{"delhiCommunity":true}`
	normal := `{"type":"http","name":"Delhi fixture","target":"` + target + `","regionMode":"auto","intervalSeconds":300}`
	req := f.request
	readMonitor := func(raw string) (m monitorapi.Monitor) {
		f.t.Helper()
		if err := json.Unmarshal([]byte(raw), &m); err != nil || m.ID == "" {
			f.t.Fatal("invalid monitor response", err)
		}
		return m
	}
	allowed := readMonitor(req("POST", monitors, first, "", normal, origin, 201, owner))
	foreign := readMonitor(req("POST", monitors, second, "", normal, origin, 201, other))
	defer f.exec("DELETE FROM overline.monitors WHERE (workspace=$1 AND id=$2) OR (workspace=$3 AND id=$4)", owner, allowed.ID, other, foreign.ID)

	f.exec(`INSERT INTO overline.community_customer_project(slot,workspace,endpoint,verified_until)
VALUES (true,$1,$2,$3)`, owner, target, time.Now().Add(time.Hour).Unix())
	defer f.exec("DELETE FROM overline.community_customer_project WHERE workspace=$1", owner)
	if allowed.Region != "iad1" || allowed.DelhiCommunity {
		f.t.Fatal("an automatic monitor opted in to Delhi")
	}
	req("PATCH", monitors+"/"+allowed.ID, first, "", selectDelhi, origin, 409, owner)
	req("POST", optIn, first, "", enable, origin, 403)
	req("POST", optIn, first, "", enable, origin, 403, other)
	req("POST", optIn, first, "", enable, "https://unexpected.example", 403, owner)
	req("POST", optIn, "", legacy, enable, origin, 401)
	req("POST", optIn, first, legacy, enable, origin, 403, owner)
	req("POST", "/admin/workspace/"+visit+"/api/community-opt-in", first, "", enable, origin, 404)

	for _, entry := range []struct{ session, bearer, path string }{
		{second, "", monitors}, {"", key, "/v1/monitors"}, {"", legacy, "/v1/monitors"},
	} {
		if b := req("GET", entry.path, entry.session, entry.bearer, "", origin, 200); strings.Contains(b, `"delhiBeta"`) {
			f.t.Fatal("admission was advertised outside the selected dashboard project")
		}
	}
	req("POST", optIn, first, "", enable, origin, 200, owner)
	req("PATCH", monitors+"/"+foreign.ID, second, "", selectDelhi, origin, 409, other)
	req("PATCH", "/v1/monitors/"+allowed.ID, "", legacy, selectDelhi, origin, 403)
	req("PATCH", monitors+"/"+allowed.ID, first, "", `{"region":"del1","regionMode":"pinned"}`, origin, 400, owner)
	req("PATCH", monitors+"/"+allowed.ID, first, "", `{"secondaryRegions":["del1"]}`, origin, 400, owner)

	memberHash := fmt.Sprintf("%x", sha256.Sum256([]byte(second)))
	f.exec("INSERT INTO overline.organization_members(organization,user_id,role,joined) VALUES($1,$2,'member',0)", owner, other)
	defer f.exec("DELETE FROM overline.organization_members WHERE organization=$1 AND user_id=$2", owner, other)
	f.exec("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,0)", other, owner)
	f.exec("UPDATE overline.app_sessions SET workspace=$1 WHERE token_hash=$2", owner, memberHash)
	defer f.exec("UPDATE overline.app_sessions SET workspace=$1 WHERE token_hash=$2", other, memberHash)
	req("POST", optIn, second, "", disable, origin, 403, owner)
	req("PATCH", monitors+"/"+allowed.ID, second, "", selectDelhi, origin, 403, owner)

	selected := readMonitor(req("PATCH", monitors+"/"+allowed.ID, first, "", selectDelhi, origin, 200, owner))
	if !selected.DelhiCommunity || selected.Region != "iad1" || selected.RegionMode != "auto" {
		f.t.Fatal("Delhi comparison changed the managed primary policy")
	}
	checkDelhiEvidence(f, owner, selected.ID, first, second, key)
	req("PATCH", monitors+"/"+allowed.ID, first, "", `{"target":"https://example.com/healthz","expectedTarget":"https://example.com/health","replaceTarget":true,"delhiCommunity":true}`, origin, 409, owner)
	if current := readMonitor(req("GET", monitors+"/"+allowed.ID, first, "", "", origin, 200, owner)); !current.DelhiCommunity || current.Target == nil || *current.Target != target {
		f.t.Fatal("rejected change modified the monitor")
	}
	req("POST", optIn, first, "", disable, origin, 200, owner)
	if current := readMonitor(req("GET", monitors+"/"+allowed.ID, first, "", "", origin, 200, owner)); current.DelhiCommunity {
		f.t.Fatal("owner opt-out left the monitor eligible")
	}
}

func checkDelhiEvidence(f developerFixture, owner, monitor, first, member, key string) {
	f.t.Helper()
	f.t.Setenv("P95_COMMUNITY_CUSTOMER_BETA", "1")
	const launchOrigin = "http://localhost:3000"
	const device = "delhi-read-fixture"
	now := time.Now().Unix()
	f.exec(`UPDATE overline.community_gate SET enabled=true WHERE slot`)
	defer f.exec(`UPDATE overline.community_gate SET enabled=false WHERE slot`)
	f.exec(`INSERT INTO overline.community_host(slot,device,state,expires,stop_at,policy,last_poll,guided,ongoing_at)
 VALUES(true,$1,'active',$2,253402300799,'delhi-ongoing-1',$2,true,$2)`, device, now)
	defer f.exec(`DELETE FROM overline.community_host WHERE device=$1`, device)
	f.exec(`INSERT INTO overline.community_customer_consent(slot,device,state) VALUES(true,$1,'accepted')`, device)
	const sample = `INSERT INTO overline.community_customer_jobs
 (id,device,workspace,monitor,project_revision,consent_revision,issued,measured,status,duration_ms,facts)
 SELECT $1,c.device,p.workspace,$2,p.revision,CASE WHEN $3::bool THEN c.revision ELSE gen_random_uuid() END,$4,$4,$5,150,$6::jsonb
 FROM overline.community_customer_consent c JOIN overline.community_customer_project p USING(slot) WHERE c.slot`
	addSample := func(validRevision bool, at int64, status int, dns string) {
		f.t.Helper()
		var facts any
		if status != 0 {
			facts = fmt.Sprintf(`{"validUntil":%d,"tls":"1.3","hsts":true,"csp":false,"nosniff":true,"dnsDigest":%q}`, now+3600, dns)
		}
		f.exec(sample, uuid.NewString(), monitor, validRevision, at, status, facts)
	}
	addSample(true, now-1800, 200, "before")
	addSample(false, now-1200, 200, "after")
	addSample(true, now-60, 200, "after")
	readDelhi := func(path, session, bearer string) monitorapi.RegionSource {
		f.t.Helper()
		result := f.request("GET", path+monitor+"/regions?range=24h", session, bearer, "", launchOrigin, 200, owner)
		var regions monitorapi.RegionalHistory
		if err := json.Unmarshal([]byte(result), &regions); err != nil || regions.Primary != "iad1" || strings.Contains(result, "dnsDigest") {
			f.t.Fatal("invalid primary region or exposed DNS fingerprint", err)
		}
		for _, source := range regions.Sources {
			if source.Region == monitorapi.DelhiRegion {
				if source.ExpectedIntervalSeconds != 1800 || len(source.Items) != 2 || len(source.Analytics) == 0 {
					f.t.Fatal("Delhi history included another revision or lacked its own analytics")
				}
				return source
			}
		}
		f.t.Fatal("Delhi comparison not found")
		return monitorapi.RegionSource{}
	}
	for _, viewer := range []string{first, member} {
		source := readDelhi("/app/api/monitors/", viewer, "")
		if facts := source.Website; source.CoverageGap != nil || facts == nil || facts.DNSChanged == nil || !*facts.DNSChanged || !facts.DNSObserved || !facts.HSTS || facts.CSP || !facts.NoSniff {
			f.t.Fatal("dashboard did not receive current scoped website observations")
		}
	}
	if source := readDelhi("/v1/monitors/", "", key); source.Website != nil || source.CoverageGap != nil {
		f.t.Fatal("developer read leaked website observations or corrupted regional freshness")
	}
	addSample(true, now-5, 0, "")
	if source := readDelhi("/app/api/monitors/", first, ""); source.CoverageGap == nil || source.Website != nil {
		f.t.Fatal("missing response appeared as fresh security evidence")
	}
}
