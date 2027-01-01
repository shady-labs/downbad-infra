package identity

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/brand"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

// This fixture needs a privileged local connection solely to seed test users
// and remove audit rows. All HTTP calls use the restricted application role.
func TestAccountAndAdminLifecycle(t *testing.T) {
	runtimeURL, adminURL := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL"), os.Getenv("TEST_ADMIN_URL")
	if runtimeURL == "" || adminURL == "" {
		t.Skip("requires local disposable PostgreSQL and TEST_ADMIN_URL")
	}
	var target string
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	fixturePool := func(conn string) *pgxpool.Pool {
		loc, err := url.Parse(conn)
		if err != nil || (loc.Hostname() != "localhost" && loc.Hostname() != "127.0.0.1" && loc.Hostname() != "::1") || !strings.HasPrefix(loc.Path, "/cockblock_go_test") || loc.RawQuery != "" {
			t.Fatal("expected local disposable database")
		}
		if target != "" && target != loc.Host+loc.Path {
			t.Fatal("test database mismatch")
		}
		target = loc.Host + loc.Path
		store, err := postgres.Open(ctx, conn, os.Getenv("OVERLINE_DATABASE_CA"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Close)
		return store.Pool()
	}
	pool, admin := fixturePool(runtimeURL), fixturePool(adminURL)
	prefix := "id-" + uuid.NewString()[:8]
	owner, subject := prefix+"-owner", prefix+"-user"
	ownerToken, userToken, workspaceToken := opaque(), opaque(), "ovl_"+opaque()
	stamp := time.Now().UnixMilli()
	defer func() {
		cleanup, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		for _, sql := range []string{
			"DELETE FROM overline.admin_audit WHERE actor IN ($1,$2)",
			"DELETE FROM overline.app_users WHERE id IN ($1,$2)",
			"DELETE FROM overline.workspaces WHERE slug IN ($1,$2,$1||'-extra')",
		} {
			if _, err := admin.Exec(cleanup, sql, owner, subject); err != nil {
				t.Error(err)
			}
		}
	}()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for uid, token := range map[string]string{owner: ownerToken, subject: userToken} {
		exec("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Identity fixture',$2)", uid, stamp)
		exec("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,'Fixture',$3)", uid, digest(opaque()), stamp)
		exec("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,$2)", uid, stamp)
		exec("INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires) VALUES($1,$2,$2,$3)", digest(token), uid, stamp+sessionLife.Milliseconds())
	}
	exec("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,'Extra',$3)", owner+"-extra", digest(workspaceToken), stamp)
	var busy bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM overline.platform_admins WHERE owner_since IS NOT NULL)").Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if busy {
		t.Skip("an owner already exists in the disposable database")
	}
	exec("INSERT INTO overline.platform_admins(user_id,granted,owner_since) VALUES($1,$2,$2)", owner, stamp-1000)
	origin := brand.Pilot
	requests := 0
	app, err := New(pool, origin, func(w http.ResponseWriter, r *http.Request, slug string) {
		requests++
		if slug != subject || r.URL.Path != "/app/api/monitors" {
			t.Error("incorrect visit scope")
		}
		w.WriteHeader(204)
	})
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, path string, body object, status int, extra ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-overline-session", Value: token})
		}
		for _, c := range extra {
			req.AddCookie(c)
		}
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		if result.Code != status {
			t.Fatalf("%s %s returned %d expected %d", method, path, result.Code, status)
		}
		return result
	}
	parse := func(r *httptest.ResponseRecorder) object {
		t.Helper()
		var result object
		if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, kind := range []string{"register", "login"} {
		opts := request("", "/app/auth/"+kind+"/options", object{"name": "Test", "handle": prefix}, 200)
		data := parse(opts)
		if data["challenge"] == nil || data["timeout"] != float64(120000) {
			t.Fatal("options envelope changed")
		}
		if kind == "register" {
			extensions, _ := data["extensions"].(object)
			if extensions["credProps"] != true {
				t.Fatal("registration must request credential properties")
			}
			selection := data["authenticatorSelection"].(object)
			if selection["userVerification"] != "required" || selection["residentKey"] != "required" {
				t.Fatal("registration must require UV and discoverability")
			}
		} else if data["userVerification"] != "required" {
			t.Fatal("login UV must be required")
		}
		challenge := opts.Result().Cookies()[0]
		if challenge.Name != "__Host-overline-challenge" || challenge.MaxAge != 300 {
			t.Fatal("invalid challenge cookie")
		}
		code := 400
		if kind == "login" {
			code = 401
		}
		verify := "/app/auth/" + kind + "/verify"
		request("", verify, object{}, code, challenge)
		replay := request("", verify, object{}, 400, challenge)
		if !strings.Contains(replay.Body.String(), "expired") {
			t.Fatal("challenge reused")
		}
	}
	// Simulate a discoverable ES256 credential with user verification and no attestation.
	passkey := func(t *testing.T) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		encode := base64.RawURLEncoding.EncodeToString
		id := make([]byte, 32)
		rand.Read(id)
		legacy := origin == brand.Pilot
		rpName := "pninefive.xyz"
		loginPath := "/app/auth/login/options"
		if legacy {
			rpName = "overline-pilot.vercel.app"
			loginPath = "/app/auth/login/original-options"
		}
		rp := sha256.Sum256([]byte(rpName))
		client := func(kind string, options object) []byte {
			b, e := json.Marshal(object{"type": "webauthn." + kind, "challenge": options["challenge"], "origin": origin})
			if e != nil {
				t.Fatal(e)
			}
			return b
		}
		credential := func(response object) object {
			return object{"id": encode(id), "rawId": encode(id), "type": "public-key", "response": response}
		}
		opts := request("", "/app/auth/register/options", object{"name": "Passkey", "handle": "pk" + prefix}, 200)
		data := parse(opts)
		if data["rp"].(object)["id"] != rpName {
			t.Fatal("wrong signup RP")
		}
		user := data["user"].(object)["id"]
		cose, e := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: key.X.FillBytes(make([]byte, 32)), -3: key.Y.FillBytes(make([]byte, 32))})
		if e != nil {
			t.Fatal(e)
		}
		auth := append(rp[:], 0x45, 0, 0, 0, 0)
		auth = append(auth, make([]byte, 16)...)
		auth = append(auth, 0, 32)
		auth = append(auth, id...)
		auth = append(auth, cose...)
		att, e := cbor.Marshal(object{"fmt": "none", "attStmt": object{}, "authData": auth})
		if e != nil {
			t.Fatal(e)
		}
		registration := credential(object{"clientDataJSON": encode(client("create", data)), "attestationObject": encode(att)})
		registration["clientExtensionResults"] = object{"credProps": object{"rk": true}}
		created := request("", "/app/auth/register/verify", registration, 201, opts.Result().Cookies()[0])
		session := parse(request(created.Result().Cookies()[0].Value, "/app/auth/session", nil, 200))
		slug := session["workspace"].(object)["slug"]
		defer exec("DELETE FROM overline.workspaces WHERE slug=$1", slug)
		defer exec("DELETE FROM overline.app_users WHERE handle=$1", "pk"+prefix)
		defer exec("DELETE FROM overline.admin_audit WHERE actor IN (SELECT id FROM overline.app_users WHERE handle=$1)", "pk"+prefix)

		// Sign-in evidence is separate from creation and backup proof. Exercise
		// pre-tracking keys by clearing the scope on the disposable account.
		checkMigration := func(status string, nativeSaved, legacyUsed bool) any {
			t.Helper()
			view := parse(request(ownerToken, "/admin/overview", nil, 200))
			if view["settings"].(object)["passkey_tracking_since"] == nil {
				t.Fatal("missing tracking start")
			}
			for _, entry := range view["users"].([]any) {
				row := entry.(object)
				if row["handle"] != "pk"+prefix {
					continue
				}
				if row["passkey_status"] != status || row["native_saved"] != nativeSaved || (row["legacy_login"] != nil) != legacyUsed {
					t.Fatalf("wrong migration summary: %v %v %v", row["passkey_status"], row["native_saved"], row["legacy_login"])
				}
				for _, field := range []string{"rp_scope", "public_key", "credential", "counter", "passkeys", "last_used"} {
					if _, ok := row[field]; ok {
						t.Fatalf("unexpected admin field %s", field)
					}
				}
				return row["legacy_login"]
			}
			t.Fatal("missing account")
			return nil
		}
		checkMigration("pending", !legacy, false)
		exec("UPDATE overline.app_passkeys SET rp_scope=NULL,last_used=$2 WHERE id=$1", encode(id), stamp)
		checkMigration("unknown", false, false)
		// Reuse a pilot credential from the related site. Keep testing rejected
		// assertions and single-use challenge consumption on the new origin.
		origin = brand.Public
		for _, status := range []int{401, 200} {
			login := request("", loginPath, object{}, 200)
			if parse(login)["rpId"] != rpName {
				t.Fatal("passkey RP changed")
			}
			c := client("get", parse(login))
			hash := sha256.Sum256(c)
			flags := append(rp[:], 5, 0, 0, 0, 1)
			signed := sha256.Sum256(append(flags, hash[:]...))
			sig, e := ecdsa.SignASN1(rand.Reader, key, signed[:])
			if e != nil {
				t.Fatal(e)
			}
			if status == 401 {
				sig[len(sig)-1] ^= 1
			}
			body := credential(object{"clientDataJSON": encode(c), "authenticatorData": encode(flags), "signature": encode(sig), "userHandle": user})
			cookie := login.Result().Cookies()[0]
			verified := request("", "/app/auth/login/verify", body, status, cookie)
			if status == 200 {
				if legacy {
					checkMigration("pending", false, true)
				} else {
					checkMigration("migrated", true, false)
				}
				if (parse(verified)["upgrade"] != nil) != legacy {
					t.Fatal("unexpected upgrade prompt")
				}
				if legacy && parse(verified)["upgrade"].(object)["excludeCredentials"] != nil {
					t.Fatal("first native save included an old-domain credential")
				}
				loginToken := verified.Result().Cookies()[0].Value
				workspace := parse(request(loginToken, "/app/auth/session", nil, 200))["workspace"].(object)
				if workspace["slug"] != slug {
					t.Fatal("new login lost workspace access")
				}
			}
			request("", "/app/auth/login/verify", body, 400, cookie)
			if status == 401 {
				checkMigration("unknown", false, false)
			}
		}
		token := created.Result().Cookies()[0].Value
		const backup = "/app/auth/passkeys/"
		request("", backup+"list", object{}, 401)
		request(token, backup+"delete", object{}, 404)
		cancelled := request(token, backup+"options", object{}, 200)
		proofPath := backup + "options"
		if legacy {
			proofPath = backup + "window-options"
		}
		proof := request(token, proofPath, object{}, 200, cancelled.Result().Cookies()[0])
		request(token, backup+"register", object{}, 400, cancelled.Result().Cookies()[0])
		request(userToken, backup+"register", object{}, 400, proof.Result().Cookies()[0])
		assertion := func(options object, count byte) object {
			c := client("get", options)
			hash := sha256.Sum256(c)
			flags := append(rp[:], 5, 0, 0, 0, count)
			signed := sha256.Sum256(append(flags, hash[:]...))
			sig, e := ecdsa.SignASN1(rand.Reader, key, signed[:])
			if e != nil {
				t.Fatal(e)
			}
			return credential(object{"clientDataJSON": encode(c), "authenticatorData": encode(flags), "signature": encode(sig), "userHandle": user})
		}
		if legacy {
			origin = brand.Pilot
		}
		var oldLogin any
		if legacy {
			oldLogin = checkMigration("pending", false, true)
		}
		// A backup proof can classify a previously unknown key.
		exec("UPDATE overline.app_passkeys SET rp_scope=NULL WHERE id=$1", encode(id))
		verifiedProof := assertion(parse(proof), 2)
		origin = brand.Public
		reg := request(token, backup+"register", verifiedProof, 200, proof.Result().Cookies()[0])
		request(token, backup+"register", object{}, 400, proof.Result().Cookies()[0])
		options := parse(reg)
		if options["rp"].(object)["id"] != "pninefive.xyz" {
			t.Fatal("backup did not use native RP")
		}
		initialKey, initialID, initialRP := key, bytes.Clone(id), rp
		rp = sha256.Sum256([]byte("pninefive.xyz"))
		if options["authenticatorSelection"].(object)["userVerification"] != "required" {
			t.Fatal("verification required")
		}
		excluded, _ := options["excludeCredentials"].([]any)
		if legacy && len(excluded) != 0 || !legacy && (len(excluded) != 1 || excluded[0].(object)["id"] != encode(id)) {
			t.Fatal("wrong backup exclusions")
		}
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		rand.Read(id)
		cose, e = cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: key.X.FillBytes(make([]byte, 32)), -3: key.Y.FillBytes(make([]byte, 32))})
		if e != nil {
			t.Fatal(e)
		}
		auth = append(rp[:], 0x45, 0, 0, 0, 0)
		auth = append(auth, make([]byte, 16)...)
		auth = append(auth, 0, 32)
		auth = append(auth, id...)
		auth = append(auth, cose...)
		att, e = cbor.Marshal(object{"fmt": "none", "attStmt": object{}, "authData": auth})
		if e != nil {
			t.Fatal(e)
		}
		request(token, backup+"verify", credential(object{"clientDataJSON": encode(client("create", options)), "attestationObject": encode(att)}), 200, reg.Result().Cookies()[0])
		request(token, backup+"verify", object{}, 400, reg.Result().Cookies()[0])
		if legacy && checkMigration("pending", true, true) != oldLogin {
			t.Fatal("backup proof counted as a login")
		}
		if legacy {
			// A new key saved in one browser has never been used to sign in.
			// A different browser can still sign in with the original key.
			nativeKey, nativeID, nativeRP := key, id, rp
			key, id, rp = initialKey, initialID, initialRP
			again := request("", loginPath, object{}, 200)
			response := request("", "/app/auth/login/verify", assertion(parse(again), 3), 200, again.Result().Cookies()[0])
			if body := parse(response); body["ok"] != true || body["upgrade"] != nil {
				t.Fatal("saved but unused native passkey prompted for migration again")
			}
			checkMigration("pending", true, true)
			// The same user can still explicitly add a backup using the old key.
			current := response.Result().Cookies()[0].Value
			proof := request(current, backup+"window-options", object{}, 200)
			origin = brand.Pilot
			signed := assertion(parse(proof), 4)
			origin = brand.Public
			explicit := parse(request(current, backup+"register", signed, 200, proof.Result().Cookies()[0]))
			descriptors, _ := explicit["excludeCredentials"].([]any)
			if explicit["rp"].(object)["id"] != "pninefive.xyz" || len(descriptors) != 1 || descriptors[0].(object)["id"] != encode(nativeID) {
				t.Fatal("explicit backup lost native duplicate protection")
			}
			key, id, rp = nativeKey, nativeID, nativeRP
		}
		if len(parse(request(token, backup+"list", object{}, 200))["passkeys"].([]any)) != 2 {
			t.Fatal("missing backup")
		}
		list := func() map[string]any {
			return parse(request(token, backup+"list", object{}, 200))["passkeys"].([]any)[0].(map[string]any)
		}
		ref := list()["id"]
		label := object{"id": ref, "label": "Personal laptop"}
		request("", backup+"label", label, 401)
		request(ownerToken, backup+"label", label, 404)
		request(token, backup+"label", object{"id": ref, "label": strings.Repeat("x", 49)}, 400)
		request(token, backup+"label", label, 200)
		if list()["label"] != "Personal laptop" || list()["lastUsed"] == nil {
			t.Fatal("backup label or usage missing")
		}
		login := request("", "/app/auth/login/options", object{}, 200)
		request("", "/app/auth/login/verify", assertion(parse(login), 1), 200, login.Result().Cookies()[0])
		checkMigration("migrated", true, legacy)
		// Reuse the original credential after adding and using a native backup.
		if legacy {
			nativeID := encode(id)
			key, id, rp = initialKey, initialID, initialRP
			// An original-site assertion finishes only a window challenge issued
			// and redeemed by pninefive. It must not broaden normal sign-in.
			const win = "/app/auth/login/window-options"
			const verify = "/app/auth/login/verify"
			origin = brand.Pilot
			request("", win, object{}, 404)
			for _, tc := range []struct {
				options, prompt, finish string
				status                  int
			}{
				{"/app/auth/login/options", brand.Pilot, brand.Public, 401},
				{"/app/auth/login/options", brand.Public, brand.Public, 401},
				{win, brand.Public, brand.Public, 401},
				{win, brand.Pilot, brand.Pilot, 400},
				{win, brand.Pilot, brand.Public, 200},
			} {
				origin = brand.Public
				attempt := request("", tc.options, object{}, 200)
				cookie := attempt.Result().Cookies()[0]
				origin = tc.prompt
				proof := assertion(parse(attempt), 5)
				origin = tc.finish
				result := request("", verify, proof, tc.status, cookie)
				if tc.status == 200 {
					if response := parse(result); response["ok"] != true || response["upgrade"] != nil {
						t.Fatal("old-key window offered another migration after direct sign-in")
					}
					cookies := result.Result().Cookies()
					if len(cookies) != 2 || cookies[1].Value != "" || cookies[1].MaxAge >= 0 {
						t.Fatal("old-key window left a creation challenge")
					}
					current := cookies[0].Value
					session := parse(request(current, "/app/auth/session", nil, 200))
					if session["workspace"].(object)["slug"] != slug {
						t.Fatal("passkey window lost existing workspace")
					}
				}
				origin = brand.Public
				request("", verify, proof, 400, cookie)
			}
			// An unclassified credential might belong to the new site.
			exec("UPDATE overline.app_passkeys SET rp_scope=NULL WHERE id=$1", nativeID)
			origin = brand.Public
			again := request("", win, object{}, 200)
			origin = brand.Pilot
			oldProof := assertion(parse(again), 6)
			origin = brand.Public
			retry := request("", verify, oldProof, 200, again.Result().Cookies()[0])
			offer := parse(retry)["upgrade"].(object)
			if offer["rp"].(object)["id"] != "pninefive.xyz" || offer["user"].(object)["id"] != user {
				t.Fatal("upgrade changed the RP or user")
			}
			unknown, _ := offer["excludeCredentials"].([]any)
			if len(unknown) != 1 || unknown[0].(object)["id"] != nativeID {
				t.Fatal("unclassified passkey missing from exclusions")
			}
			// Wrong session cannot use the challenge. Failure consumes it
			// without signing the user out or deleting their old passkey.
			cookies := retry.Result().Cookies()
			current := cookies[0].Value
			request(userToken, backup+"verify", object{}, 400, cookies[1])
			request(current, backup+"verify", object{}, 400, cookies[1])
			request(current, backup+"verify", object{}, 400, cookies[1])
			request(current, "/app/auth/session", nil, 200)
			exec("UPDATE overline.app_passkeys SET rp_scope='native' WHERE id=$1", nativeID)
			origin = brand.Pilot
			original := request("", "/app/auth/login/options", object{}, 200)
			request("", verify, assertion(parse(original), 7), 200, original.Result().Cookies()[0])
			if checkMigration("migrated", true, true) == oldLogin {
				t.Fatal("missing latest original-site sign-in")
			}
			origin = brand.Public
		}
		exec("UPDATE overline.app_sessions SET expires=0 WHERE token_hash=$1", digest(token))
		request(token, backup+"options", object{}, 401)
	}
	t.Run("pilot passkey on pninefive", passkey)
	origin = brand.Public
	t.Run("new pninefive passkey", passkey)
	request(ownerToken, "/app/auth/workspace/select", object{"slug": subject}, 404)
	request(ownerToken, "/app/auth/workspace/link", object{"key": workspaceToken}, 200)
	request(userToken, "/app/auth/workspace/link", object{"key": workspaceToken}, 409)
	if parse(request(ownerToken, "/app/api/workspace", nil, 200))["slug"] != owner+"-extra" {
		t.Fatal("link did not select workspace")
	}
	request(ownerToken, "/app/auth/workspace/select", object{"slug": owner}, 200)
	request(ownerToken, "/admin", nil, 204)
	request(userToken, "/admin/overview", nil, 403)
	t.Run("community offer authorization", func(t *testing.T) {
		const offers, adminOffers = "/app/api/community-offers", "/admin/community-offers"
		view := object{"action": "view", "id": uuid.NewString()}
		request("", offers, view, 401)
		request(userToken, offers, view, 404)
		request(userToken, adminOffers, nil, 403)
		if parse(request(ownerToken, adminOffers, nil, 200))["probes"] == nil {
			t.Fatal("missing administrator offer list")
		}
		origin = "https://foreign.example"
		request(userToken, offers, view, 403)
		origin = brand.Public
	})
	t.Run("community applications", func(t *testing.T) {
		const application, queue = "/app/api/community-probes", "/admin/community-applications"
		t.Setenv("P95_COMMUNITY_APPLICATIONS_OPEN", "")
		t.Setenv("P95_COMMUNITY_SIGNING_SEED", opaque())
		if anonymous := parse(request("", application, nil, 200)); anonymous["signedIn"] != false || anonymous["applicationsOpen"] != false {
			t.Fatal("anonymous request advertised a session or open enrollment")
		}
		request("", application, object{"action": "remove", "id": opaque()}, 401)
		request(userToken, application, object{"action": "connect", "locator": opaque()}, 409)
		request(userToken, queue, nil, 403)
		id := uuid.NewString()
		exec(`INSERT INTO overline.community_contributors(id,user_id,device,state,created,pair_until,trial_ends)
 VALUES($1,$2,$3,'pending',$4,$4,$4::bigint+3600)`, id, subject, opaque(), time.Now().Unix())
		if other := parse(request(ownerToken, application, nil, 200)); other["state"] != "none" || other["id"] != nil {
			t.Fatal("application crossed account boundaries")
		}
		if own := parse(request(userToken, application, nil, 200)); own["state"] != "pending" || own["id"] != id {
			t.Fatal("contributor did not receive their application")
		}
		request(userToken, queue, object{"action": "approve", "id": id}, 403)
		origin = "https://foreign.example"
		request(ownerToken, queue, object{"action": "approve", "id": id}, 403)
		origin = brand.Public
		request(ownerToken, queue, object{"action": "approve", "id": id}, 200)
		request(ownerToken, queue, object{"action": "revoke", "id": id}, 200)
		var count int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM overline.admin_audit
 WHERE actor=$1 AND target=$2 AND action IN ('community application approve','community application revoke')
 AND detail='' AND decision='allow'`, owner, id).Scan(&count); err != nil || count != 2 {
			t.Fatal("review did not record both administrator actions", err)
		}
		declined := uuid.NewString()
		exec(`INSERT INTO overline.community_contributors(id,user_id,device,state,created,pair_until,trial_ends)
 VALUES($1,$2,$3,'pending',$4,$4,$4::bigint+3600)`, declined, subject, opaque(), time.Now().Unix())
		request(userToken, queue, object{"action": "decline", "id": declined}, 403)
		request(ownerToken, queue, object{"action": "decline", "id": declined}, 200)
		if read := parse(request(userToken, application, nil, 200)); read["state"] != "declined" || read["id"] != declined || read["device"] != nil {
			t.Fatal("invalid private decline response")
		}
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM overline.admin_audit
 WHERE actor=$1 AND target=$2 AND action='community application decline' AND detail='' AND decision='allow'`, owner, declined).
			Scan(&count); err != nil || count != 1 {
			t.Fatal("decline was not audited", err)
		}
		request(ownerToken, application, object{"action": "remove", "id": declined}, 200)
		if read := parse(request(userToken, application, nil, 200)); read["state"] != "declined" {
			t.Fatal("another account changed the decline notice")
		}
		request(userToken, application, object{"action": "remove", "id": declined}, 200)
		if read := parse(request(userToken, application, nil, 200)); read["state"] != "none" {
			t.Fatal("notice remained after removal")
		}
	})
	const pilotPath = "/admin/community"
	request("", pilotPath, nil, 401)
	request(userToken, pilotPath, nil, 403)
	request(userToken, pilotPath, object{"action": "invite"}, 403)
	request(userToken, pilotPath, object{"action": "promote", "confirmed": true}, 403)
	request(ownerToken, pilotPath, object{}, 400)
	request(ownerToken, pilotPath, object{"action": "invite", "confirmed": true, "revision": "stale"}, 409)
	if result := parse(request(ownerToken, pilotPath, nil, 200)); result["revision"] == nil || result["invite"] != nil || result["session"] != nil {
		t.Fatal("pilot snapshot")
	}
	t.Run("pilot admin link and audit", func(t *testing.T) {
		t.Setenv("P95_COMMUNITY_SIGNING_SEED", opaque())
		snap := parse(request(ownerToken, pilotPath, nil, 200))
		if snap["state"] != "empty" {
			t.Fatal("unexpected occupied fixture")
		}
		invite := parse(request(ownerToken, pilotPath, object{"action": "invite", "confirmed": true, "revision": snap["revision"], "stop": time.Now().Add(time.Hour).Unix()}, 200))
		code, _ := invite["invite"].(string)
		if len(code) != 43 || invite["state"] != "invited" {
			t.Fatal("invite missing")
		}
		read := parse(request(ownerToken, pilotPath, nil, 200))
		if read["invite"] != nil || read["device"] != nil {
			t.Fatal("leaked pilot data")
		}
		revoked := parse(request(ownerToken, pilotPath, object{"action": "revoke", "revision": read["revision"]}, 200))
		request(ownerToken, pilotPath, object{"action": "delete", "revision": revoked["revision"]}, 200)
		var n int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.admin_audit WHERE actor=$1 AND action LIKE 'community %' AND target='Delhi pilot' AND detail='' AND decision='allow'", owner).Scan(&n); err != nil || n != 3 {
			t.Fatal("missing sanitized audit")
		}
		ongoing := parse(request(ownerToken, pilotPath, object{"action": "invite", "skipTrial": true, "confirmed": true, "revision": "empty"}, 200))
		if ongoing["ongoing"] != true || ongoing["stop"] != float64(0) {
			t.Fatal("skip trial not visible")
		}
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.admin_audit WHERE actor=$1 AND action='community invite ongoing' AND target='Delhi pilot' AND detail='' AND decision='allow'", owner).Scan(&n); err != nil || n != 1 {
			t.Fatal("missing ongoing invite audit")
		}
		revoked = parse(request(ownerToken, pilotPath, object{"action": "revoke", "revision": ongoing["revision"]}, 200))
		request(ownerToken, pilotPath, object{"action": "delete", "revision": revoked["revision"]}, 200)
	})
	overview := parse(request(ownerToken, "/admin/overview", nil, 200))
	if overview["canManageAdmins"] != true || overview["handle"] != owner {
		t.Fatal("owner not recognized")
	}
	const manage = "/admin/manage"
	request(ownerToken, manage, object{"action": "suspend", "target": owner}, 403)
	request(ownerToken, manage, object{"action": "policy", "target": subject, "monitors": 42, "hooks": 2, "servers": 1, "agentSignup": true, "webhookSignup": false}, 200)
	entry := parse(request(ownerToken, manage, object{"action": "enter", "target": subject}, 200))
	visit := "/admin/workspace/" + entry["id"].(string)
	request(ownerToken, visit, nil, 204)
	request(userToken, visit+"/context", nil, 403)
	if parse(request(ownerToken, visit+"/api/workspace", nil, 200))["slug"] != subject {
		t.Fatal("visit selected wrong workspace")
	}
	request(ownerToken, visit+"/api/monitors", object{}, 204)
	if requests != 1 {
		t.Fatal("wrong number of dashboard requests")
	}
	if parse(request(ownerToken, "/app/api/workspace", nil, 200))["slug"] != owner {
		t.Fatal("visit changed session")
	}
	request(ownerToken, manage, object{"action": "exit", "target": entry["id"]}, 200)
	ended := request(ownerToken, visit+"/api/monitors", object{}, 403)
	if ended.Header().Get("X-Visit-Ended") != "1" || requests != 1 {
		t.Fatal("expired visit reached dashboard")
	}
	var audited int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.admin_audit WHERE actor=$1 AND target=$2 AND action='workspace request' AND detail='POST /monitors'", owner, subject).Scan(&audited); err != nil || audited != 1 {
		t.Fatal("missing visit write audit", err)
	}
	request(ownerToken, manage, object{"action": "grant-admin", "target": subject}, 200)
	request(userToken, "/admin/overview", nil, 401)
	exec("UPDATE overline.app_sessions SET expires=$1 WHERE token_hash=$2", time.Now().Add(sessionLife+time.Second).UnixMilli(), digest(userToken))
	request(userToken, "/admin/overview", nil, 200)
	request(userToken, manage, object{"action": "revoke-admin", "target": owner}, 403)
	request(ownerToken, manage, object{"action": "revoke-admin", "target": subject}, 200)
	request(userToken, "/admin/overview", nil, 403)
	request(ownerToken, manage, object{"action": "suspend", "target": subject}, 200)
	request(userToken, "/app/api/workspace", nil, 401)
	request(ownerToken, manage, object{"action": "restore", "target": subject}, 200)
	request(userToken, "/app/api/workspace", nil, 401)
	// Offboarding removes the account, never the audit identity. An expired
	// row remains in storage but no longer appears on the admin dashboard.
	request(userToken, "/admin/overview", nil, 403)
	exec("DELETE FROM overline.app_users WHERE id=$1", subject)
	mockSecret := "fixture-" + opaque()
	request(ownerToken, manage, object{"action": "grant-admin", "target": owner, "reason": mockSecret}, 403)
	exec("INSERT INTO overline.admin_audit(id,actor,action,target,detail,created) VALUES($1,$2,'enter',$3,'',$4)", uuid.NewString(), subject, "expired-fixture", stamp-91*24*60*60*1000)
	view := request(ownerToken, "/admin/overview", nil, 200)
	if strings.Contains(view.Body.String(), mockSecret) || strings.Contains(view.Body.String(), entry["id"].(string)) || strings.Contains(view.Body.String(), "expired-fixture") {
		t.Fatal("restricted audit data in overview")
	}
	seenAllowed, seenDenied, seenVisit := false, false, false
	for _, raw := range parse(view)["audit"].([]any) {
		row := raw.(object)
		switch {
		case row["actor"] == owner && row["action"] == "revoke-admin" && row["target"] == subject:
			seenAllowed = row["decision"] == "allow" && row["outcome"] == "applied"
		case row["actor"] == subject && row["action"] == "revoke-admin" && row["target"] == owner:
			seenDenied = row["handle"] == nil && row["decision"] == "deny" && row["outcome"] == "rejected"
		case row["actor"] == owner && row["action"] == "workspace request" && row["workspace"] == subject:
			seenVisit = row["outcome"] == "authorized" && row["decision"] == "allow"
		}
	}
	if !seenAllowed || !seenDenied || !seenVisit {
		t.Fatal("missing decision after offboarding", seenAllowed, seenDenied, seenVisit)
	}
	var retained, restricted bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM overline.admin_audit WHERE actor=$1 AND target='expired-fixture'),
		NOT has_table_privilege('overline.admin_audit','UPDATE,DELETE,TRUNCATE')`, subject).Scan(&retained, &restricted); err != nil || !retained || !restricted {
		t.Fatal("unexpected audit retention or runtime privileges", err)
	}
	request(ownerToken, "/app/auth/sign-out", object{}, 204)
	request(ownerToken, "/app/api/workspace", nil, 401)
}
