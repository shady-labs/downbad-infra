package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func checkObservations(t *testing.T, request assistantRequest, owner, other, first, second, legacy, cli, url, asset, stage string) {
	t.Helper()
	const origin = "http://localhost:3000"
	const path = "/v1/observations"
	const keys = "/app/api/developers"
	history := path + "?assetId=" + asset
	type grant struct {
		Token string
		Key   struct{ ID, ObservationAssetID string }
	}
	issue := func(session, workspace, config string) grant {
		t.Helper()
		var g grant
		raw := request("POST", keys, session, "", config, origin, 201, workspace)
		if json.Unmarshal([]byte(raw), &g) != nil || g.Token == "" || g.Key.ID == "" {
			t.Fatal("missing credential")
		}
		return g
	}
	writer := fmt.Sprintf(`{"name":"source","observationAssetId":%q,"scopes":["observations:write"],"expiresInDays":1}`, asset)
	const reader = `{"name":"history","scopes":["observations:read"],"expiresInDays":1}`
	request("POST", keys, second, "", writer, origin, 404, other)
	request("POST", keys, first, "", writer, origin, 403)
	request("POST", keys, first, "", strings.Replace(writer, `"observations:write"`, `"observations:write","assets:write"`, 1), origin, 400, owner)
	request("POST", keys, first, "", strings.Replace(reader, "read", "write", 1), origin, 400, owner)
	w, r, foreign := issue(first, owner, writer), issue(first, owner, reader), issue(second, other, reader)
	if w.Key.ObservationAssetID != asset {
		t.Fatal("source binding missing")
	}
	request("GET", history, "", "", "", "", 401)
	request("GET", history, "", foreign.Token, "", "", 404)
	request("GET", history, "", r.Token, "", "", 403, other)
	request("GET", history, "", w.Token, "", "", 403)
	request("GET", history, "", legacy, "", "", 404)
	request("GET", "/app/api/observations", first, "", "", origin, 404, owner)
	request("GET", history+"&assetId="+stage, "", r.Token, "", "", 400)
	request("POST", path, "", r.Token, "{}", "", 403)

	now := time.Now().UnixMilli()
	ref := uuid.NewString()
	event := func(id string, observed, expiry int64) string {
		return fmt.Sprintf(`{"version":1,"eventId":%q,"assetId":%q,"rule":"access","ruleVersion":"v2","observedAt":%d,"outcome":"fail","setting":"authentication.password","evidenceRef":%q,"expiresAt":%d}`, id, asset, observed, ref, expiry)
	}
	active := event("current", now-4000, now+60000)
	request("POST", path, "", w.Token, strings.Replace(active, asset, stage, 1), "", 403)
	request("POST", path, "", w.Token, strings.Replace(active, "access", "dns", 1), "", 409)
	request("POST", path, "", w.Token, strings.Replace(active, "access", "image", 1), "", 409)
	request("POST", path, "", w.Token, active, "", 403, other)
	if strings.Contains(request("POST", path, "", w.Token, strings.Replace(active, "{", `{"raw":"sensitive",`, 1), "", 400), "sensitive") {
		t.Fatal("reflected rejected data")
	}

	run := func(token string, success bool, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), cli, append([]string{"--json", "observations"}, args...)...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "DOWNBAD_URL=" + url, "DOWNBAD_TOKEN=" + token}
		out, err := cmd.CombinedOutput()
		if (err == nil) != success || strings.Contains(string(out), token) {
			t.Fatal("unexpected CLI result", args[0])
		}
		return string(out)
	}
	file := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(file, []byte(active), 0600); err != nil {
		t.Fatal(err)
	}
	run(r.Token, false, "record", file)
	run(foreign.Token, false, "list", asset)
	type receipt struct {
		ID         string
		ReceivedAt int64
		Replayed   bool
	}
	var initial, retry receipt
	if json.Unmarshal([]byte(run(w.Token, true, "record", file)), &initial) != nil || initial.ID == "" || initial.ReceivedAt < now || initial.Replayed {
		t.Fatal("bad original receipt")
	}
	if json.Unmarshal([]byte(run(w.Token, true, "record", file)), &retry) != nil || retry.ID != initial.ID || retry.ReceivedAt != initial.ReceivedAt || !retry.Replayed {
		t.Fatal("changed receipt on retry")
	}
	request("POST", path, "", w.Token, strings.Replace(active, "v2", "v3", 1), "", 409)

	state := func(want string) {
		t.Helper()
		var data struct {
			Items []struct {
				ID     string
				Checks []struct{ Name, State string }
			}
		}
		raw := request("GET", "/app/api/assets", first, "", "", origin, 200, owner)
		if json.Unmarshal([]byte(raw), &data) != nil || strings.Contains(raw, ref) {
			t.Fatal("unexpected inventory projection")
		}
		for _, a := range data.Items {
			if a.ID == asset {
				for _, c := range a.Checks {
					if c.Name == "access" && c.State == want {
						return
					}
				}
			}
		}
		t.Fatal("expected coverage state", want)
	}
	// An older event received later cannot roll back coverage.
	request("POST", path, "", w.Token, event("old", now-5000, now-4500), "", 201)
	state("fresh")
	type item struct {
		ID, EventID, RuleVersion, State, Outcome, GapReason, Setting string
		ObservedAt, ReceivedAt                                       int64
		EvidenceRef                                                  *string
	}
	var page struct {
		Asset struct{ Source, SourceID, Environment string }
		Items []item
	}
	list := func(n int) {
		t.Helper()
		raw := run(r.Token, true, "list", asset)
		if json.Unmarshal([]byte(raw), &page) != nil || len(page.Items) != n || page.Asset.Source != "manual" || page.Asset.SourceID != "node-7" || page.Asset.Environment != "prod" {
			t.Fatal("wrong observation history")
		}
	}
	list(2)
	current := page.Items[0]
	if current.ID != initial.ID || current.ObservedAt != now-4000 || current.ReceivedAt != initial.ReceivedAt || current.RuleVersion != "v2" || current.Outcome != "fail" || current.Setting != "authentication.password" || page.Items[1].Setting != "" || current.EvidenceRef == nil || *current.EvidenceRef != ref || page.Items[1].EvidenceRef != nil || page.Items[1].State != "expired" {
		t.Fatal("lost provenance or exposed expired evidence")
	}
	request("POST", path, "", w.Token, event("expired", now-3000, now-2500), "", 201)
	state("stale")
	gap := fmt.Sprintf(`{"version":1,"eventId":"missing","assetId":%q,"rule":"access","ruleVersion":"v2","observedAt":%d,"outcome":"gap","gapReason":"disconnected"}`, asset, now-2000)
	request("POST", path, "", w.Token, gap, "", 201)
	request("POST", path, "", w.Token, gap, "", 200)
	request("POST", path, "", w.Token, event("tie", now-2000, now+60000), "", 201)
	state("pending")
	list(5)
	if page.Items[0].GapReason != "disconnected" || page.Items[0].State != "gap" {
		t.Fatal("lost gap")
	}
	request("POST", path, "", w.Token, event("next", now-1000, now+60000), "", 201)
	state("fresh")
	request("DELETE", keys+"/"+w.Key.ID, first, "", "", origin, 204, owner)
	request("POST", path, "", w.Token, active, "", 401)
	run(w.Token, false, "record", file)
	list(6)
	if page.Items[0].State != "disconnected" || page.Items[0].EvidenceRef != nil {
		t.Fatal("revoked evidence still available")
	}
	replacement := issue(first, owner, writer)
	request("POST", path, "", replacement.Token, active, "", 200)
	state("pending")
	list(6)
	// Concurrent first deliveries must produce exactly one durable receipt.
	payload := event("concurrent", now, now+60000)
	results := make(chan receipt, 2)
	for range 2 {
		go func() {
			var got receipt
			defer func() { results <- got }()
			req, err := http.NewRequestWithContext(t.Context(), "POST", url+path, strings.NewReader(payload))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+replacement.Token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if json.NewDecoder(resp.Body).Decode(&got) != nil ||
				(resp.StatusCode != 201 && resp.StatusCode != 200) || (resp.StatusCode == 200) != got.Replayed {
				got = receipt{}
			}
		}()
	}
	a, b := <-results, <-results
	if a.ID == "" || a.ID != b.ID || a.Replayed == b.Replayed || a.ReceivedAt != b.ReceivedAt {
		t.Fatal("concurrent replay was not idempotent")
	}
	list(7)
	state("fresh")
	request("DELETE", keys+"/"+replacement.Key.ID, first, "", "", origin, 204, owner)
	request("DELETE", keys+"/"+r.Key.ID, first, "", "", origin, 204, owner)
	request("DELETE", keys+"/"+foreign.Key.ID, second, "", "", origin, 204, other)
}
