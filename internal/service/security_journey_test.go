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

// Follow one website across reporter intake, member review, the notification
// queue and CLI verification. The synthetic destination is never dispatched.
func checkSecurityJourney(t *testing.T, request assistantRequest, seed func(string, ...any), workspace, session, cli, url string) {
	t.Helper()
	const routes = "/app/api/security-notifications"
	const baseline = "/app/api/baselines"
	const reporter = "/v1/observations/website"
	member := func(method, path, body string, status int) string {
		t.Helper()
		return request(method, path, session, "", body, "http://localhost:3000", status, workspace)
	}
	hook := uuid.NewString()
	seed("INSERT INTO overline.subscriptions(workspace,id,name,url,event,created) VALUES($1,$2,'test','https://example.invalid/test','both',0)", workspace, hook)
	defer seed("DELETE FROM overline.subscriptions WHERE workspace=$1 AND id=$2", workspace, hook)
	member("POST", routes, fmt.Sprintf(`{"subscriptionId":%q,"environment":"prod","minimumSeverity":"high"}`, hook), 201)
	var asset struct{ ID string }
	raw := member("POST", "/app/api/assets", `{"kind":"domain","source":"website","sourceId":"journey","environment":"prod","owner":"ops","name":"journey.example.invalid","checks":[{"name":"certificate-expiry","enabled":true,"supported":true,"freshForSeconds":120}]}`, 200)
	if json.Unmarshal([]byte(raw), &asset) != nil || asset.ID == "" {
		t.Fatal("journey asset")
	}
	var keys []string
	defer func() {
		for _, id := range keys {
			member("DELETE", "/app/api/developers/"+id, "", 204)
		}
	}()
	issue := func(scope, binding string) string {
		t.Helper()
		var g struct {
			Token string
			Key   struct{ ID string }
		}
		raw := member("POST", "/app/api/developers", fmt.Sprintf(`{"name":"journey","scopes":[%q],"expiresInDays":1%s}`, scope, binding), 201)
		if json.Unmarshal([]byte(raw), &g) != nil || g.Token == "" {
			t.Fatal("journey grant")
		}
		keys = append(keys, g.Key.ID)
		return g.Token
	}
	writer := issue("observations:write", fmt.Sprintf(`,"observationAssetId":%q`, asset.ID))
	reader := issue("findings:read", "")
	now := time.Now().UnixMilli()
	cert := func(seq, days int) string {
		return fmt.Sprintf(`{"assetId":%q,"eventId":"cert-%d","rule":"certificate-expiry","observedAt":%d,"evidenceRef":%q,"expiresAt":%d,"facts":{"validUntil":%d}}`, asset.ID, seq, now-5000+int64(seq)*1000, uuid.NewString(), now+60000, now+int64(days)*86400000)
	}
	submit := func(body string, status int) string {
		t.Helper()
		var r struct{ ID string }
		raw := request("POST", reporter, "", writer, body, "", status)
		if json.Unmarshal([]byte(raw), &r) != nil || r.ID == "" {
			t.Fatal("journey receipt")
		}
		return r.ID
	}
	checkState := func(want string) {
		t.Helper()
		raw := member("GET", baseline+"?assetId="+asset.ID+"&environment=prod&rule=certificate-expiry", "", 200)
		var b struct{ State string }
		if json.Unmarshal([]byte(raw), &b) != nil || b.State != want {
			t.Fatalf("comparison %q, want %q", b.State, want)
		}
	}
	var finding string
	checkDeliveries := func(want string) {
		t.Helper()
		var h struct {
			History []struct{ SubscriptionID, Kind, FindingID string }
		}
		if json.Unmarshal([]byte(member("GET", routes, "", 200)), &h) != nil {
			t.Fatal("history")
		}
		var kinds []string
		for _, row := range h.History {
			if row.SubscriptionID != hook {
				continue
			}
			if row.FindingID == "" || finding != "" && row.FindingID != finding {
				t.Fatal("finding changed")
			}
			finding = row.FindingID
			kinds = append(kinds, row.Kind)
		}
		if strings.Join(kinds, ",") != want {
			t.Fatalf("history %v, want %s", kinds, want)
		}
	}
	initial := submit(cert(1, 90), 201)
	member("POST", baseline, fmt.Sprintf(`{"assetId":%q,"environment":"prod","category":"encryption","rule":"certificate-expiry","observationId":%q,"revision":0}`, asset.ID, initial), 201)
	checkState("matched")
	checkDeliveries("")
	failure := cert(2, 5)
	if submit(failure, 201) != submit(failure, 200) {
		t.Fatal("duplicate receipt")
	}
	checkState("drift")
	checkDeliveries("opened")
	submit(fmt.Sprintf(`{"assetId":%q,"eventId":"cert-3","rule":"certificate-expiry","observedAt":%d,"gapReason":"timeout"}`, asset.ID, now-2000), 201)
	checkState("gap")
	checkDeliveries("opened")
	submit(cert(4, 90), 201)
	checkState("matched")
	checkDeliveries("recovered,opened")
	cmd := exec.CommandContext(t.Context(), cli, "--json", "findings", "inspect", finding)
	cmd.Env = []string{"HOME=" + t.TempDir(), "DOWNBAD_URL=" + url, "DOWNBAD_TOKEN=" + reader}
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "resolved") {
		t.Fatal("CLI did not confirm verified recovery")
	}
	member("DELETE", routes+"?subscriptionId="+hook, "", 204)
}
