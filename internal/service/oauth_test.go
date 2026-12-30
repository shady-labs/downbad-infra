package service

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"

	"github.com/shady-labs/cockblock-api/internal/brand"
)

const issuerURL = "https://api.pninefive.xyz"
const resourceURL = issuerURL + "/mcp"
const chatCallback = "https://chatgpt.com/connector_platform_oauth_redirect"

func checkOAuth(f developerFixture, owner, other, session, foreign string) {
	t := f.t
	request := func(method, target, body, origin, token, bearer string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if token != "" {
			r.AddCookie(&http.Cookie{Name: f.cookie, Value: token})
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if target == resourceURL {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d", method, r.URL.Path, w.Code, status)
		}
		return w
	}
	get := func(target, cookie string, status int) string {
		return request("GET", target, "", brand.Public, cookie, "", status).Body.String()
	}
	meta := issuerURL + "/.well-known/oauth-protected-resource/mcp"
	unauth := request("POST", resourceURL, "", "", "", "", 401)
	if !strings.Contains(unauth.Header().Get("WWW-Authenticate"), meta) || !strings.Contains(get(meta, "", 200), resourceURL) {
		t.Fatal("missing OAuth challenge")
	}
	if !strings.Contains(get(issuerURL+"/.well-known/oauth-authorization-server", "", 200), `"authorization_response_iss_parameter_supported":true`) {
		t.Fatal("missing callback issuer metadata")
	}
	const challengePath = "/.well-known/openai-apps-challenge"
	t.Setenv("PNINEFIVE_OPENAI_CHALLENGE", "")
	get(issuerURL+challengePath, "", 404)
	t.Setenv("PNINEFIVE_OPENAI_CHALLENGE", "fixture-proof")
	if get(issuerURL+challengePath, "", 200) != "fixture-proof" {
		t.Fatal("domain proof")
	}
	get(brand.Public+challengePath, "", 404)
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {"pninefive-openai"}, "redirect_uri": {chatCallback}, "state": {"a&b =+"}, "resource": {resourceURL}, "scope": {"monitors:read servers:read"}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}}
	const authorize = brand.Public + "/app/auth/oauth/authorize?"
	target := authorize + q.Encode()
	if !strings.Contains(get(target, "", 200), "Sign in to pninefive") {
		t.Fatal("no sign-in recovery")
	}
	get(brand.Public+"/app/auth/oauth/style.css", "", 200)
	get(target+"&state=other", session, 400)
	for key, bad := range map[string]string{"redirect_uri": chatCallback + "/wrong", "client_id": "other", "resource": brand.Public + "/mcp", "code_challenge_method": "plain", "code_challenge": "broken", "state": ""} {
		original := q.Get(key)
		q.Set(key, bad)
		get(authorize+q.Encode(), session, 400)
		q.Set(key, original)
	}
	invalidScope := request("GET", strings.Replace(target, "monitors", "private", 1), "", brand.Public, session, "", 302)
	callback, err := invalidScope.Result().Location()
	if err != nil || callback.Query().Get("iss") != issuerURL || callback.Query().Get("error") != "invalid_scope" || callback.Query().Get("state") != q.Get("state") {
		t.Fatal("invalid scope callback")
	}
	form := func(decision string) string {
		page := get(target, session, 200)
		if !strings.Contains(page, owner) || strings.Contains(page, other) || strings.Contains(page, session) {
			t.Fatal("wrong project or session disclosure")
		}
		v := url.Values{"decision": {decision}}
		for _, field := range regexp.MustCompile(`type="hidden" name="([^"]+)" value="([^"]+)"`).FindAllStringSubmatch(page, -1) {
			v.Set(field[1], field[2])
		}
		return v.Encode()
	}
	post := func(body string, status int) url.Values {
		t.Helper()
		resp := request("POST", target, body, brand.Public, session, "", status)
		if status != 200 {
			return nil
		}
		link := regexp.MustCompile(`href="(https://chatgpt.com/[^"]+)"`).FindStringSubmatch(resp.Body.String())
		if link == nil || !strings.Contains(resp.Body.String(), "0;url="+link[1]) {
			t.Fatal("missing callback")
		}
		u, err := url.Parse(html.UnescapeString(link[1]))
		if err != nil || !strings.HasPrefix(u.String(), chatCallback+"?") || u.Query().Get("iss") != issuerURL || u.Query().Get("state") != q.Get("state") {
			t.Fatal("invalid callback")
		}
		return u.Query()
	}
	deny := form("deny")
	if v := post(deny, 200); v.Get("error") != "access_denied" || v.Has("code") {
		t.Fatal("failed to deny")
	}
	post(strings.Replace(deny, "deny", "allow", 1), 409)
	allow := form("allow")
	request("POST", target, allow, brand.Pilot, session, "", 404)
	request("POST", target, allow, brand.Public, foreign, "", 403)
	request("POST", target+"&other=1", allow, brand.Public, session, "", 403)
	post(allow+"&decision=allow", 400)
	code := post(allow, 200).Get("code")
	post(allow, 409)
	exchange := func(params url.Values) map[string]any {
		t.Helper()
		params.Set("client_id", "pninefive-openai")
		params.Set("resource", resourceURL)
		res := request("POST", issuerURL+"/oauth/token", params.Encode(), "", "", "", 200)
		var data map[string]any
		if json.Unmarshal(res.Body.Bytes(), &data) != nil || data["scope"] != "monitors:read servers:read" {
			t.Fatal("unexpected scope")
		}
		return data
	}
	data := exchange(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {chatCallback}, "code_verifier": {verifier}})
	access := data["access_token"].(string)
	const list = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_monitors","arguments":{}}}`
	check := func(key string) {
		t.Helper()
		read := request("POST", resourceURL, list, "", "", key, 200).Body.String()
		if !strings.Contains(read, owner) || strings.Contains(read, other) {
			t.Fatal("wrong OAuth monitor result")
		}
	}
	check(access)
	request("GET", issuerURL+"/v1/workspace", "", "", "", access, 401)
	request("POST", brand.Public+"/mcp", list, "", "", access, 401)
	next := exchange(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {data["refresh_token"].(string)}})
	request("POST", resourceURL, list, "", "", access, 401)
	check(next["access_token"].(string))
	revoke := url.Values{"client_id": {"pninefive-openai"}, "token": {next["refresh_token"].(string)}}
	request("POST", issuerURL+"/oauth/revoke", revoke.Encode(), "", "", "", 200)
	revoked := request("POST", resourceURL, list, "", "", next["access_token"].(string), 401)
	if !strings.Contains(revoked.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Fatal("missing reconnect challenge")
	}
}
