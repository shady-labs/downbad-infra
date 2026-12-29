package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func checkBaselines(t *testing.T, request assistantRequest, seed func(string, ...any), workspace, foreign, session, other, visit, legacy string) {
	t.Helper()
	const origin = "http://localhost:3000"
	const dashboard = "/app/api/baselines"
	const api = "/v1/baselines"
	const assetBody = `{"kind":"service","source":"service","sourceId":"baseline","environment":"prod","owner":"ops","name":"baseline.example.invalid","checks":[{"name":"access","enabled":true,"supported":true,"freshForSeconds":300},{"name":"dns-change","enabled":true,"supported":true,"freshForSeconds":300}]}`
	var a struct{ ID string }
	if json.Unmarshal([]byte(request("POST", "/app/api/assets", session, "", assetBody, origin, 200, workspace)), &a) != nil || a.ID == "" {
		t.Fatal("missing baseline asset")
	}
	query := "?assetId=" + a.ID + "&environment=prod&rule=access"
	type key struct {
		Token string
		Key   struct{ ID string }
	}
	issue := func(scope, binding string) key {
		t.Helper()
		var k key
		raw := request("POST", "/app/api/developers", session, "", fmt.Sprintf(`{"name":"baseline","scopes":[%q],"expiresInDays":1%s}`, scope, binding), origin, 201, workspace)
		if json.Unmarshal([]byte(raw), &k) != nil || k.Token == "" {
			t.Fatal("missing key")
		}
		return k
	}
	reader := issue("findings:read", "")
	writer := issue("observations:write", fmt.Sprintf(`,"observationAssetId":%q`, a.ID))
	request("GET", api+query, "", legacy, "", "", 404)
	request("GET", api+query, "", writer.Token, "", "", 403)
	request("GET", dashboard+query, session, "", "", origin, 403)
	request("GET", dashboard+query, other, "", "", origin, 404, foreign)
	request("GET", dashboard+query+"&rule=access", session, "", "", origin, 400, workspace)
	request("GET", "/admin/workspace/"+visit+"/api/baselines"+query, other, "", "", origin, 404)
	request("POST", api, "", reader.Token, "{}", "", 403)
	request("POST", dashboard, session, reader.Token, "{}", origin, 403, workspace)
	now := time.Now().UnixMilli()
	ref := uuid.NewString()
	send := func(name, setting string, delta int64) string {
		t.Helper()
		body := fmt.Sprintf(`{"version":1,"assetId":%q,"eventId":%q,"rule":"access","ruleVersion":"v1","observedAt":%d,"outcome":"pass","expiresAt":%d,"evidenceRef":%q`, a.ID, name, now-delta, now+300000, ref)
		if setting != "" {
			body += fmt.Sprintf(`,"setting":%q`, setting)
		}
		var receipt struct{ ID string }
		if json.Unmarshal([]byte(request("POST", "/v1/observations", "", writer.Token, body+"}", "", 201)), &receipt) != nil || receipt.ID == "" {
			t.Fatal("missing reading")
		}
		if setting != "" {
			request("POST", "/v1/observations", "", writer.Token, body+"}", "", 200)
			request("POST", "/v1/observations", "", writer.Token, strings.Replace(body, setting, "exposure.internal", 1)+"}", "", 409)
		}
		return receipt.ID
	}
	check := func(want string, revision int) string {
		t.Helper()
		var got struct {
			State    string
			Revision int
			History  []struct {
				AcceptedBy string
				Revision   int
			}
		}
		s := request("GET", api+query, "", reader.Token, "", "", 200)
		if json.Unmarshal([]byte(s), &got) != nil || got.State != want || got.Revision != revision || len(got.History) != revision || strings.Contains(s, ref) {
			t.Fatalf("baseline state %q revision %d want %q %d", got.State, got.Revision, want, revision)
		}
		for i, item := range got.History {
			if item.AcceptedBy != "user:"+workspace || item.Revision != revision-i {
				t.Fatal("incorrect acceptance history")
			}
		}
		return s
	}
	approval := func(id string, rev int) string {
		return fmt.Sprintf(`{"assetId":%q,"environment":"prod","rule":"access","category":"exposure","observationId":%q,"revision":%d}`, a.ID, id, rev)
	}
	accept := func(body string, status int) {
		t.Helper()
		request("POST", dashboard, session, "", body, origin, status, workspace)
	}
	check("pending", 0)
	old := send("stale", "exposure.private", 600000)
	check("stale", 0)
	accept(approval(old, 0), 409)
	first := send("initial", "exposure.private", 60000)
	check("unapproved", 0)
	accept(strings.Replace(approval(first, 0), "prod", "stage", 1), 404)
	accept(strings.Replace(approval(first, 0), "exposure", "updates", 1), 409)
	request("POST", dashboard, other, "", approval(first, 0), origin, 404, foreign)
	accept(approval(first, 0), 201)
	check("matched", 1)
	second := send("intended", "exposure.public", 50000)
	if !strings.Contains(check("drift", 1), `"differences":["setting"]`) {
		t.Fatal("pass-to-pass setting change missing")
	}
	accept(approval(first, 1), 409)
	accept(approval(second, 0), 409)
	accept(approval(second, 1), 201)
	accept(approval(second, 1), 409)
	check("matched", 2)
	send("reversal", "exposure.private", 40000)
	check("drift", 2)
	send("late", "exposure.public", 45000)
	check("drift", 2)
	unknown := send("untyped", "", 30000)
	check("incomparable", 2)
	accept(approval(unknown, 2), 409)

	// Both typed website readings passed and matched their individual source
	// expectations. The second still differs from the owner's approved value.
	query = strings.Replace(query, "access", "dns-change", 1)
	for i, ch := range []string{"d", "e", "d"} {
		digest := strings.Repeat(ch, 64)
		event := fmt.Sprintf(`{"assetId":%q,"eventId":"dns-%d","rule":"dns-change","observedAt":%d,"expiresAt":%d,"evidenceRef":%q,"facts":{"expected":%q,"observed":%q}}`, a.ID, i, now-20000+int64(i), now+300000, ref, digest, digest)
		raw := request("POST", "/v1/observations/website", "", writer.Token, event, "", 201)
		var reading struct{ ID string }
		if json.Unmarshal([]byte(raw), &reading) != nil || reading.ID == "" {
			t.Fatal("website observation ID")
		}
		if i == 0 {
			accept(strings.Replace(approval(reading.ID, 0), "access", "dns-change", 1), 201)
		}
		result := check([]string{"matched", "drift", "matched"}[i], 1)
		if strings.Contains(result, digest) {
			t.Fatal("leaked DNS fingerprint")
		}
	}
	seed("UPDATE overline.developer_keys SET revoked=$3 WHERE workspace=$1 AND id=$2", workspace, writer.Key.ID, time.Now().UnixMilli())
	check("disconnected", 1)
}
