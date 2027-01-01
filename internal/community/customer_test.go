package community

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func (f *fixture) signCustomer(t *testing.T, fields map[string]any) envelope {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return envelope{f.device, b64.EncodeToString(b), b64.EncodeToString(ed25519.Sign(f.keyClient, b))}
}

func (f *fixture) customerPoll(t *testing.T, action string) envelope {
	t.Helper()
	return f.signCustomer(t, map[string]any{
		"v": 2, "type": action, "device": f.device, "at": f.clock.Unix(), "nonce": token(16),
	})
}

func (f *fixture) customerAction(t *testing.T, action string, body map[string]any, want int) map[string]any {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	if _, exists := body["session"]; !exists && f.session != "" {
		body["session"] = f.session
	}
	w := f.call("browser/"+action, body)
	if w.Code != want {
		t.Fatalf("%s got %d, want %d", action, w.Code, want)
	}
	var out map[string]any
	if want == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if action == "redeem-review" {
			cookies := w.Result().Cookies()
			if len(cookies) != 1 || cookies[0].Name != reviewCookie || cookies[0].MaxAge != 900 ||
				cookies[0].Path != "/" || cookies[0].Domain != "" ||
				!cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
				t.Fatal("review did not issue a host-only restricted session")
			}
			f.auth = cookies[0]
			f.session, _ = out["session"].(string)
			if f.session == "" {
				t.Fatal("review lacks session")
			}
		}
	}
	return out
}

func (f *fixture) customerAdmin(t *testing.T, action, workspace, endpoint string, want error) map[string]any {
	t.Helper()
	s := f.manage(t, adminCommand{}, nil)
	return f.manage(t, adminCommand{
		Action: action, Revision: s["revision"].(string), Confirmed: true,
		Workspace: workspace, Endpoint: endpoint,
	}, want)
}

func (f *fixture) customerJob(t *testing.T, endpoint string) customerAssignment {
	t.Helper()
	w := f.call("beta-poll", f.customerPoll(t, "beta-poll"))
	var env envelope
	if w.Code != http.StatusOK || !strict(w.Body.Bytes(), &env) {
		t.Fatalf("customer poll returned %d", w.Code)
	}
	data, _ := b64.DecodeString(env.Payload)
	sig, _ := b64.DecodeString(env.Signature)
	var job customerAssignment
	if !ed25519.Verify(f.key.Public().(ed25519.PublicKey), data, sig) || !strict(data, &job) ||
		job.Version != 2 || job.Type != "job" || job.Device != f.device || job.Target != endpoint ||
		job.Policy != CustomerPolicy || job.Expires-job.Issued != lifetime {
		t.Fatal("invalid assignment contract or extra customer metadata")
	}
	if _, valid := decode(job.Scope, 32); !valid {
		t.Fatal("missing scoped DNS identifier")
	}
	return job
}

func (f *fixture) customerExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) customerWorkspace(t *testing.T) string {
	t.Helper()
	workspace := token(12)
	f.customerExec(t, `INSERT INTO overline.workspaces(slug,token_hash,name,created)
VALUES ($1,$1,'Delhi comparison fixture',$2)`, workspace, f.clock.Unix())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := f.pool.Exec(ctx, "DELETE FROM overline.monitors WHERE workspace=$1", workspace); err != nil {
			t.Error(err)
		}
		if _, err := f.pool.Exec(ctx, "DELETE FROM overline.workspaces WHERE slug=$1", workspace); err != nil {
			t.Error(err)
		}
	})
	return workspace
}

func TestCustomerReviewUsesExistingPairedDevice(t *testing.T) {
	f := setup(t)
	f.enroll(t, true)
	workspace := f.customerWorkspace(t)
	const endpoint = "https://example.test/health"
	const publicEndpoint = "https://example.com/health"
	f.lookupTXT = func(_ context.Context, domain string) ([]string, error) {
		if domain != "_pninefive-delhi.example.com." {
			t.Errorf("lookup requested unapproved proof name %q", domain)
		}
		return []string{customerProof(workspace, publicEndpoint+"/different")}, nil
	}
	f.customerAdmin(t, "admit-customer-project", workspace, endpoint, ErrInput)
	f.customerAdmin(t, "admit-customer-project", workspace, publicEndpoint, ErrTransition)
	f.lookupTXT = func(_ context.Context, domain string) ([]string, error) {
		if domain != "_pninefive-delhi.example.com." {
			t.Errorf("lookup requested unapproved proof name %q", domain)
		}
		return []string{customerProof(workspace, publicEndpoint)}, nil
	}
	f.customerAdmin(t, "admit-customer-project", workspace, publicEndpoint, nil)
	f.customerAdmin(t, "offer-customer-scope", "", "", nil)
	originalSession := f.session

	// The original ongoing host cookie expires. The same existing local key
	// can start a new, short browser session after that point.
	f.clock = f.clock.Add(49 * time.Hour)
	f.customerAction(t, "status", nil, http.StatusUnauthorized)
	proof := f.customerPoll(t, "beta-review")
	wrong := proof
	wrong.Signature = token(ed25519.SignatureSize)
	if f.call("beta-review", wrong).Code != http.StatusForbidden {
		t.Fatal("rejected signer could request review")
	}
	f.auth, f.session = nil, ""
	w := f.call("beta-review", proof)
	var signed envelope
	if w.Code != http.StatusOK || !strict(w.Body.Bytes(), &signed) {
		t.Fatalf("paired review returned %d", w.Code)
	}
	payload, _ := b64.DecodeString(signed.Payload)
	sig, _ := b64.DecodeString(signed.Signature)
	var review struct {
		Claim string `json:"claim"`
	}
	if !ed25519.Verify(f.key.Public().(ed25519.PublicKey), payload, sig) ||
		json.Unmarshal(payload, &review) != nil || review.Claim == "" {
		t.Fatal("review lacked a valid signed claim")
	}
	value := f.customerAction(t, "redeem-review", map[string]any{"review": review.Claim}, http.StatusOK)
	var scopeState string
	var revision, activeDevice, existingSession string
	if err := f.pool.QueryRow(t.Context(), `SELECT c.device,c.state,c.revision::text,h.session_id
FROM overline.community_customer_consent c JOIN overline.community_host h ON h.slot=c.slot WHERE c.slot`).
		Scan(&activeDevice, &scopeState, &revision, &existingSession); err != nil ||
		activeDevice != f.device || scopeState != "pending" || revision == "" || value["session"] == "" ||
		existingSession != originalSession || f.session == originalSession {
		t.Fatal("renewal changed the paired identity or implicitly accepted the new scope", err)
	}
	w = f.call("browser/redeem-review", map[string]any{"review": review.Claim})
	if w.Code < 400 || w.Code >= 500 {
		t.Fatalf("single-use review replay returned %d", w.Code)
	}
	if got := f.call("beta-review", proof).Code; got != http.StatusConflict {
		t.Fatalf("device proof replay returned %d", got)
	}
	f.customerAction(t, "delete", nil, http.StatusForbidden)
	f.customerAction(t, "accept-customer-scope", map[string]any{
		"session": token(16), "policy": CustomerPolicy, "consent": true, "customerRevision": revision,
	}, http.StatusForbidden)
	f.customerAction(t, "accept-customer-scope", map[string]any{
		"policy": CustomerPolicy, "consent": true, "customerRevision": revision,
	}, http.StatusOK)
	var changes int
	if err := f.pool.QueryRow(t.Context(), `SELECT
count(*) FROM overline.community_customer_audit WHERE action='accept' AND revision=$1::uuid`,
		revision).Scan(&changes); err != nil || changes != 1 {
		t.Fatal("expected one auditable acceptance for revision", err)
	}
	f.clock = f.clock.Add(15*time.Minute + time.Second)
	f.customerAction(t, "status", nil, http.StatusUnauthorized)
	legacy := f.job(t, f.call("poll", f.poll()))
	if f.call("result", f.result(legacy.ID)).Code != 204 {
		t.Fatal("renewal invalidated the first-party pilot")
	}
}

func TestCustomerDispatchBoundaries(t *testing.T) {
	t.Setenv("P95_COMMUNITY_CUSTOMER_BETA", "1")
	t.Setenv("VERCEL_ENV", "")
	f := setup(t)
	f.enroll(t, true)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := f.pool.Exec(ctx, "UPDATE overline.community_gate SET customer_next_at=0 WHERE slot"); err != nil {
			t.Error(err)
		}
	})

	workspace, monitor := f.customerWorkspace(t), token(12)
	const endpoint = "https://example.com/health"
	f.customerExec(t, `INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due,delhi_community)
VALUES ($1,$2,'Fixture','http',$3,300,8,500,2,false,0,0,true)`, workspace, monitor, endpoint)
	f.customerExec(t, `INSERT INTO overline.community_customer_project(slot,workspace,endpoint,verified_until,enabled)
VALUES (true,$1,$2,$3,true)`, workspace, endpoint, f.clock.Add(2*time.Hour).Unix())
	f.customerExec(t, `INSERT INTO overline.community_customer_consent(slot,device,state) VALUES (true,$1,'pending')`, f.device)
	if w := f.call("beta-poll", f.customerPoll(t, "beta-poll")); w.Code == http.StatusOK {
		f.job(t, w) // before host acceptance a v2 client may get v1 health work only
	} else if w.Code != http.StatusNoContent {
		t.Fatalf("pending host consent returned %d", w.Code)
	}
	f.customerExec(t, `UPDATE overline.community_customer_consent SET state='accepted' WHERE slot`)
	f.clock = f.clock.Add(300 * time.Second)
	first := f.customerJob(t, endpoint)
	customerResult := func(job customerAssignment) map[string]any {
		return map[string]any{
			"v": 2, "type": "beta-result", "device": f.device, "at": f.clock.Unix(),
			"id": job.ID, "status": 200, "firstMs": 0, "totalMs": 24,
			"facts": map[string]any{"validUntil": f.clock.Add(time.Hour).Unix(), "tls": "1.3",
				"hsts": true, "csp": false, "nosniff": true, "dnsDigest": token(32)},
		}
	}
	bad := customerResult(first)
	bad["facts"] = map[string]any{"body": "synthetic fixture"}
	if f.call("beta-result", f.signCustomer(t, bad)).Code != http.StatusForbidden {
		t.Fatal("non-typed website content was accepted")
	}
	result := f.signCustomer(t, customerResult(first))
	wire, _ := json.Marshal(result)
	acceptedResult, err := f.worker(t.Context(), "beta-result", wire)
	if err != nil || acceptedResult.code != http.StatusNoContent {
		t.Fatalf("customer result returned %d, err %v", acceptedResult.code, err)
	}
	if got := f.call("beta-result", result).Code; got != http.StatusConflict {
		t.Fatalf("duplicate customer result returned %d", got)
	}
	f.clock = f.clock.Add(time.Second)
	if f.call("poll", f.poll()).Code != http.StatusNoContent {
		t.Fatal("customer job bypassed the shared five-minute floor")
	}
	f.clock = f.clock.Add(299 * time.Second)
	if w := f.call("beta-poll", f.customerPoll(t, "beta-poll")); w.Code == http.StatusOK {
		f.job(t, w)
	} else if w.Code != http.StatusNoContent {
		t.Fatalf("customer cadence returned %d", w.Code)
	}
	f.clock = f.clock.Add(time.Duration(customerInterval) * time.Second)
	second := f.customerJob(t, endpoint)
	f.customerExec(t, `UPDATE overline.community_customer_consent SET state='withdrawn',revision=gen_random_uuid() WHERE slot`)
	if f.call("beta-result", f.signCustomer(t, customerResult(second))).Code != http.StatusConflict {
		t.Fatal("received beta result after consent withdrawal")
	}
	f.customerExec(t, `UPDATE overline.community_customer_consent SET state='accepted',revision=gen_random_uuid() WHERE slot`)
	f.clock = f.clock.Add(time.Duration(customerInterval) * time.Second)
	third := f.customerJob(t, endpoint)
	f.change(t, "pause", nil)
	f.change(t, "resume", nil)
	if f.call("beta-result", f.signCustomer(t, customerResult(third))).Code != http.StatusConflict {
		t.Fatal("quick pause and resume re-enabled an outstanding customer assignment")
	}
	var accepted, official, incidents int
	if err := f.pool.QueryRow(t.Context(), `SELECT
(SELECT count(measured) FROM overline.community_customer_jobs WHERE workspace=$1),
(SELECT count(*) FROM overline.checks WHERE workspace=$1),
(SELECT count(*) FROM overline.incidents WHERE workspace=$1)`, workspace).Scan(&accepted, &official, &incidents); err != nil ||
		accepted != 1 || official != 0 || incidents != 0 {
		t.Fatal("duplicate, withdrawn or uncorroborated measurement escaped its isolation", err)
	}
}

// Rehearse the trigger even if an older API binary changes the target.
func TestCustomerComparisonStorageLifecycle(t *testing.T) {
	f := setup(t)
	f.enroll(t, true)
	legacy := f.job(t, f.call("poll", f.poll()))
	if f.call("result", f.result(legacy.ID)).Code != 204 {
		t.Fatal("legacy first-party result was rejected")
	}

	workspace, monitor := f.customerWorkspace(t), token(12)
	const endpoint = "https://example.test/health"
	const insert = `INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due,delhi_community)
VALUES ($1,$2,'Fixture','http',$3,300,8,500,2,false,0,0,true)`
	f.customerExec(t, insert, workspace, monitor, endpoint)
	_, err := f.pool.Exec(t.Context(), insert, workspace, token(12), endpoint)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "one_delhi_monitor" {
		t.Fatal("second comparison exceeded the one-monitor cap", err)
	}
	f.customerExec(t, `INSERT INTO overline.community_customer_project(slot,workspace,endpoint,verified_until,enabled)
VALUES (true,$1,$2,$3,true)`, workspace, endpoint, f.clock.Add(time.Hour).Unix())
	f.customerExec(t, `INSERT INTO overline.community_customer_consent(slot,device,state) VALUES (true,$1,'accepted')`, f.device)
	now := f.clock.Unix()
	for _, measured := range []*int64{&now, nil} {
		f.customerExec(t, `INSERT INTO overline.community_customer_jobs(id,device,workspace,monitor,project_revision,consent_revision,issued,measured)
SELECT $1,c.device,p.workspace,$2,p.revision,c.revision,$3,$4
FROM overline.community_customer_project p JOIN overline.community_customer_consent c USING(slot)`,
			token(16), monitor, now-1, measured)
	}

	check := func(selected bool, jobs, accepted int) {
		t.Helper()
		var gotSelected bool
		var gotJobs, gotAccepted int
		err := f.pool.QueryRow(t.Context(), `SELECT delhi_community,
(SELECT count(*) FROM overline.community_customer_jobs WHERE workspace=$1 AND monitor=$2),
(SELECT count(measured) FROM overline.community_customer_jobs WHERE workspace=$1 AND monitor=$2)
FROM overline.monitors WHERE workspace=$1 AND id=$2`, workspace, monitor).Scan(&gotSelected, &gotJobs, &gotAccepted)
		if err != nil || gotSelected != selected || gotJobs != jobs || gotAccepted != accepted {
			t.Fatalf("comparison state (%t,%d,%d), want (%t,%d,%d), err %v", gotSelected, gotJobs, gotAccepted, selected, jobs, accepted, err)
		}
	}
	check(true, 2, 1)
	f.customerExec(t, "UPDATE overline.monitors SET paused=true WHERE workspace=$1 AND id=$2", workspace, monitor)
	check(true, 1, 1)
	f.customerExec(t, "UPDATE overline.monitors SET target=$3 WHERE workspace=$1 AND id=$2", workspace, monitor, "https://example.test/healthz")
	check(false, 0, 0)
	var ordinary, legacyAccepted int
	err = f.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM overline.checks WHERE workspace=$1),
(SELECT count(*) FROM overline.community_jobs WHERE id=$2 AND measured IS NOT NULL)`, workspace, legacy.ID).Scan(&ordinary, &legacyAccepted)
	if err != nil || ordinary != 0 || legacyAccepted != 1 {
		t.Fatal("customer lifecycle affected official check history or the legacy pilot", err)
	}
}
