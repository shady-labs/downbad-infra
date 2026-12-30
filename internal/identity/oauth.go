package identity

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/brand"
	"net/http"
	"os"
	"regexp"
)

const OAuthHost = "api.pninefive.xyz"
const oauthIssuer = "https://" + OAuthHost
const oauthResource = oauthIssuer + "/mcp"
const oauthClientID = "pninefive-openai"
const oauthRedirect = "https://chatgpt.com/connector_platform_oauth_redirect"
const oauthAuthorizePath = "/app/auth/oauth/authorize"

var oauthScopes = deviceScopes("mcp", "read")

var challengeText = regexp.MustCompile("^[!-~]{1,1000}$")

// OAuth publishes a single pre-registered public client on the resource host.
// The consent page lives on the dashboard origin to keep session cookies there.
func OAuth(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	path := r.URL.EscapedPath()
	switch {
	case r.Host != OAuthHost:
	case r.Method == "POST" && path == "/oauth/token":
		OAuthToken(w, r, pool)
		return
	case r.Method == "POST" && path == "/oauth/revoke":
		OAuthRevoke(w, r, pool)
		return
	case r.Method != "GET":
	case path == "/.well-known/oauth-protected-resource/mcp" || path == "/.well-known/oauth-protected-resource":
		apihttp.JSON(w, 200, object{"resource": oauthResource, "authorization_servers": []string{oauthIssuer}, "scopes_supported": oauthScopes, "bearer_methods_supported": []string{"header"}})
		return
	case path == "/.well-known/oauth-authorization-server":
		apihttp.JSON(w, 200, object{
			"issuer": oauthIssuer, "authorization_endpoint": brand.Public + oauthAuthorizePath,
			"token_endpoint": oauthIssuer + "/oauth/token", "revocation_endpoint": oauthIssuer + "/oauth/revoke",
			"code_challenge_methods_supported": []string{"S256"}, "response_types_supported": []string{"code"},
			"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
			"authorization_response_iss_parameter_supported": true,
			"token_endpoint_auth_methods_supported":          []string{"none"}, "revocation_endpoint_auth_methods_supported": []string{"none"},
			"scopes_supported": oauthScopes,
		})
		return
	case path == "/.well-known/openai-apps-challenge":
		if value := os.Getenv("PNINEFIVE_OPENAI_CHALLENGE"); challengeText.MatchString(value) {
			apihttp.Text(w, 200, value)
			return
		}
	}
	apihttp.JSON(w, 404, object{"error": "Resource not found."})
}
