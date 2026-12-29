package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func checkWebsite(t *testing.T, request assistantRequest, owner, other, first, second string) {
	t.Helper()
	const origin = "http://localhost:3000"
	const keys = "/app/api/developers"
	const path = "/v1/observations/website"
	const site = `{"kind":"domain","source":"website","sourceId":"web","environment":"stage","owner":"ops","name":"site.example.invalid","checks":[{"name":"certificate-expiry","enabled":true,"supported":true,"freshForSeconds":120},{"name":"content-change","enabled":true,"supported":true,"freshForSeconds":120},{"name":"response-headers","enabled":false,"supported":true,"freshForSeconds":120}]}`
	var asset struct{ ID string }
	if json.Unmarshal([]byte(request("POST", "/app/api/assets", second, "", site, origin, 200, other)), &asset) != nil || asset.ID == "" {
		t.Fatal("website asset")
	}
	issue := func(session, workspace, scope, binding string) (string, string) {
		t.Helper()
		var g struct {
			Token string
			Key   struct{ ID string }
		}
		raw := request("POST", keys, session, "", fmt.Sprintf(`{"name":"website","scopes":[%q],"expiresInDays":1%s}`, scope, binding), origin, 201, workspace)
		if json.Unmarshal([]byte(raw), &g) != nil || g.Token == "" || g.Key.ID == "" {
			t.Fatal("website key")
		}
		return g.Token, g.Key.ID
	}
	writer, wid := issue(second, other, "observations:write", fmt.Sprintf(`,"observationAssetId":%q`, asset.ID))
	reader, rid := issue(second, other, "observations:read", "")
	foreign, fid := issue(first, owner, "observations:read", "")
	history := path + "?assetId=" + asset.ID
	request("GET", history, "", writer, "", "", 403)
	request("GET", history, "", foreign, "", "", 404)
	request("GET", history, "", reader, "", "", 403, owner)
	request("POST", path, "", reader, "{}", "", 403)
	now := time.Now().UnixMilli()
	event := func(id, rule, facts string, at int64) string {
		return fmt.Sprintf(`{"assetId":%q,"eventId":%q,"rule":%q,"observedAt":%d,"evidenceRef":%q,"expiresAt":%d,"facts":%s}`, asset.ID, id, rule, at, uuid.NewString(), now+60000, facts)
	}
	send := func(body string, status int, want string) {
		t.Helper()
		got := request("POST", path, "", writer, body, "", status)
		if want != "" && !strings.Contains(got, want) {
			t.Fatal("website receipt missing", want)
		}
	}
	old := event("run1-cert", "certificate-expiry", fmt.Sprintf(`{"validUntil":%d}`, now+1000), now-3000)
	send(strings.Replace(old, asset.ID, uuid.NewString(), 1), 403, "")
	send(old, 201, `"outcome":"fail"`)
	send(old, 200, `"replayed":true`)
	send(strings.Replace(old, fmt.Sprint(now+1000), fmt.Sprint(now+2000), 1), 409, "")
	send(event("forbidden", "response-headers", `{"hsts":true,"noSniff":true,"csp":true}`, now), 409, "")
	send(fmt.Sprintf(`{"assetId":%q,"eventId":"run2-cert","rule":"certificate-expiry","gapReason":"timeout","observedAt":%d}`, asset.ID, now-2000), 201, `"outcome":"gap"`)
	send(event("run3-cert", "certificate-expiry", fmt.Sprintf(`{"validUntil":%d}`, now+86400000*60), now-1000), 201, `"outcome":"pass"`)
	digest := strings.Repeat("c", 64)
	facts := fmt.Sprintf(`{"optIn":true,"excludedSections":1,"observed":%q,"expected":%q}`, digest, digest)
	content := event("run3-content", "content-change", facts, now-1000)
	send(strings.Replace(content, "true", "false", 1), 400, "")
	send(content, 201, `"outcome":"pass"`)
	send(strings.ReplaceAll(content, digest, strings.Repeat("d", 64)), 409, "")
	data := request("GET", history, "", reader, "", "", 200)
	if strings.Contains(data, digest) || !strings.Contains(data, `"changed":false`) || !strings.Contains(data, `"validUntil":`) || !strings.Contains(data, `"gapReason":"timeout"`) || strings.Count(data, `"eventId":`) != 4 {
		t.Fatal("incorrect website projection")
	}

	request("DELETE", keys+"/"+wid, second, "", "", origin, 204, other)
	send(old, 401, "")
	data = request("GET", history, "", reader, "", "", 200)
	if strings.Contains(data, "validUntil") || strings.Contains(data, "changed") || !strings.Contains(data, `"state":"disconnected"`) {
		t.Fatal("disconnected website evidence")
	}
	request("DELETE", keys+"/"+rid, second, "", "", origin, 204, other)
	request("DELETE", keys+"/"+fid, first, "", "", origin, 204, owner)
}
