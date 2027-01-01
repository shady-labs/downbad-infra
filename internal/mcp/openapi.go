package mcp

import (
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"net/http"
	"strings"
)

// The developer API excludes browser, installer, worker and privileged routes.
// Prefix a field with * for required, + for integer and ? for boolean.
var operations = []struct{ method, path, scope, summary, query, body string }{
	{"post", "/v1/authorization/start", "", "Start a five-minute CLI, MCP or machine request. Desktop machines include both port and challenge. Only machine enrollment may propose a public monitorTarget for separate review in the same approval.", "", "*client *access name platform +port challenge monitorTarget"},
	{"post", "/v1/authorization/poll", "", "Exchange a grant once or track machine enrollment", "", "*client *id *verifier progress"},
	{"get", "/health", "", "Check API and worker", "", ""},
	{"get", "/v1/radar", "", "Read the public feed", "", ""},
	{"get", "/v1/workspace", "workspace", "Verify current workspace", "", ""},
	{"get", "/v1/monitors", "monitors", "List monitors", "+recentChecks", ""},
	{"post", "/v1/monitors", "monitors", "Create HTTP, TCP or heartbeat monitor. HTTP and TCP require target. HTTP supports Auto or a pinned region. Omit region for Auto. Remote checks require interval ≥300s and timeout ≤8s.", "", "*name *type target region regionMode secondaryRegions +intervalSeconds +timeoutSeconds +failureThreshold +slowMs ?published ?paused"},
	{"get", "/v1/monitors/{id}", "monitors", "Get monitor", "", ""},
	{"patch", "/v1/monitors/{id}", "monitors", "Edit monitor. Changing target clears checks and server links and requires the current expectedTarget and replaceTarget=true. An open automatic incident blocks replacement.", "", "name target region regionMode secondaryRegions expectedTarget ?replaceTarget +intervalSeconds +timeoutSeconds +failureThreshold +slowMs ?published ?paused"},
	{"post", "/v1/monitors/{id}/check", "monitors", "Queue a local check. Remote locations are scheduled only.", "", ""},
	{"get", "/v1/monitors/{id}/checks", "monitors", "Read checks", "+limit +before", ""},
	{"get", "/v1/monitors/{id}/regions", "monitors", "Read selected regions with independent coverage and aligned history. Defaults to Live.", "range", ""},
	{"get", "/v1/monitors/{id}/analytics", "monitors", "Read analytics", "*range", ""},
	{"get", "/v1/servers", "servers", "Read server inventory and recent samples", "", ""},
	{"get", "/v1/servers/{id}/history", "servers", "Read server metrics", "*range", ""},
	{"get", "/v1/status-page", "status", "Read publication settings", "", ""},
	{"patch", "/v1/status-page", "status", "Update publication settings", "", "title description theme ?enabled"},
	{"get", "/v1/status-page/components", "status", "Read components", "", ""},
	{"post", "/v1/status-page/components", "status", "Create component", "", "*name state"},
	{"patch", "/v1/status-page/components/{id}", "status", "Change component", "", "name state"},
	{"get", "/v1/incidents", "incidents", "Read recent incidents", "?published", ""},
	{"post", "/v1/incidents", "incidents", "Create incident", "", "*title *message *state *impact ?published monitorId componentId"},
	{"post", "/v1/incidents/{id}/updates", "incidents", "Post update", "", "*message *state"},
	{"get", "/v1/webhooks", "alerts", "List webhook rules", "", ""},
	{"post", "/v1/webhooks", "alerts", "Create webhook", "", "*name *url event monitorId"},
	{"patch", "/v1/webhooks/{id}", "alerts", "Set webhook state", "", "*?enabled"},
	{"post", "/v1/webhooks/{id}/test", "alerts", "Queue test notification", "", ""},
	{"get", "/v1/deliveries", "alerts", "Read delivery results", "", ""},
	{"get", "/v1/findings", "findings", "List findings by most recent failure, 100 per page.", "after", ""},
	{"get", "/v1/findings/{id}", "findings", "Read a finding with evidence and lifecycle history.", "", ""},
	{"patch", "/v1/findings/{id}", "findings", "Acknowledge, assign, except until expiry or reopen. Only verified observations resolve findings.", "", "*action owner reason +expiresAt"},
	{"get", "/v1/baselines", "findings", "Compare the latest setting with its accepted revision. Approval requires a workspace session.", "*assetId *environment *rule", ""},
	{"get", "/v1/observations/website", "observations", "Read up to 100 normalized website observations and collection limits.", "*assetId", ""},
	{"post", "/v1/observations/website", "observations", "Submit one website measurement or collection gap using an asset-bound reporter. Never send raw content or secrets.", "", "*assetId *eventId *rule *+observedAt +expiresAt evidenceRef facts gapReason"},
	{"get", "/v1/observations", "observations", "Latest 100 observations for one asset in source-time order.", "*assetId", ""},
	{"post", "/v1/observations", "observations", "Submit an asset-bound v1 result or collection gap. Replay returns the original receipt.", "", "*+version *assetId *eventId *rule *ruleVersion *+observedAt *outcome evidenceRef +expiresAt gapReason setting"},
	{"get", "/v1/assets", "assets", "List authorized inventory and fresh check coverage. Ratio is null without applicable enabled checks.", "", ""},
	{"post", "/v1/assets", "assets", "Record a full snapshot keyed by environment, source and sourceId. Returns the stable asset ID.", "", "*kind *name *owner *environment *source *sourceId +lastObservedAt *checks"},
	{"get", "/v1/deployments", "deployments", "Read deployments", "", ""},
	{"post", "/v1/deployments", "deployments", "Record deploy at current server time", "", "*environment *commit"},
}

func field(s string) (string, object) {
	t := "string"
	if strings.Contains(s, "+") {
		t = "integer"
	} else if strings.Contains(s, "?") {
		t = "boolean"
	}
	name := strings.TrimLeft(s, "*+?")
	schema := object{"type": t}
	switch name {
	case "action":
		schema["enum"] = []string{"assign", "acknowledge", "except", "reopen"}
	case "assetId", "evidenceRef":
		schema["format"] = "uuid"
	case "version":
		schema["const"] = 1
	case "outcome":
		schema["enum"] = []string{"pass", "fail", "gap"}
	case "setting":
		schema["enum"] = strings.Fields("exposure.private exposure.internal exposure.public authentication.none authentication.password authentication.mfa authentication.passkey permissions.read permissions.write permissions.admin encryption.none encryption.transport encryption.at-rest encryption.both updates.manual updates.automatic updates.disabled isolation.shared isolation.dedicated environment-boundaries.separate environment-boundaries.connected")
	case "gapReason":
		schema["enum"] = []string{"timeout", "unavailable", "disconnected"}
	case "kind":
		schema["enum"] = []string{"domain", "service", "host", "identity"}
	case "lastObservedAt":
		schema["type"] = []string{"integer", "null"}
	case "checks":
		schema = object{"type": "array", "maxItems": 32, "items": object{
			"type": "object", "additionalProperties": false,
			"required": []string{"name", "enabled", "supported", "freshForSeconds"},
			"properties": object{
				"name":            object{"type": "string"},
				"enabled":         object{"type": "boolean"},
				"supported":       object{"type": "boolean"},
				"freshForSeconds": object{"type": "integer", "minimum": 1, "maximum": 2592000},
				"lastResultAt":    object{"type": []string{"integer", "null"}},
			},
		}}
	case "port":
		schema["minimum"], schema["maximum"] = 1024, 65535
	case "challenge":
		schema["pattern"] = "^[a-zA-Z0-9_-]{43}$"
	case "progress":
		schema["enum"] = []string{"running", "failed"}
	case "range":
		schema["enum"] = spans
	case "regionMode":
		schema["enum"] = []string{"auto", "pinned"}
	case "secondaryRegions":
		schema["type"] = "array"
		schema["items"] = object{"type": "string", "enum": []string{"iad1", "bom1", "sin1"}}
		schema["maxItems"], schema["uniqueItems"] = 2, true
	case "commit":
		schema["pattern"] = "^[0-9a-fA-F]{6,64}$"
	case "theme":
		schema["enum"] = []string{"light", "graphite"}
	case "impact":
		schema["enum"] = []string{"minor", "major", "maintenance"}
	case "type":
		schema["enum"] = []string{"tcp", "http", "heartbeat"}
	}
	return name, schema
}
func specification() object {
	paths := object{}
	for _, o := range operations {
		methods, ok := paths[o.path].(object)
		if !ok {
			methods = object{}
			paths[o.path] = methods
		}
		op := object{"summary": o.summary, "responses": object{"2XX": object{"description": "Successful operation", "content": object{"application/json": object{"schema": object{"type": "object"}}}}, "default": object{"description": "Request rejected or unavailable"}}}
		methods[o.method] = op
		switch o.scope {
		case "":
			op["security"] = []object{}
		case "workspace":
		default:
			suffix := ":read"
			if o.method != "get" {
				suffix = ":write"
			}
			op["x-required-scope"] = o.scope + suffix
		}
		params := []object{}
		if strings.Contains(o.path, "{id}") {
			params = append(params, object{"name": "id", "in": "path", "required": true, "schema": object{"type": "string"}})
		}
		for _, q := range strings.Fields(o.query) {
			k, v := field(q)
			if k == "range" && strings.HasSuffix(o.path, "/regions") {
				v["enum"] = append([]string{"live"}, spans...)
			}
			if k == "range" && o.scope == "servers" {
				v["enum"] = append([]string{"1m", "5m", "10m", "15m"}, spans...)
			}
			params = append(params, object{"name": k, "in": "query", "required": strings.HasPrefix(q, "*"), "schema": v})
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if o.body != "" {
			props := object{}
			schema := object{"type": "object", "properties": props}
			if o.scope == "assets" || o.scope == "observations" || o.scope == "findings" {
				schema["additionalProperties"] = false
			}
			if o.scope == "findings" {
				schema["oneOf"] = []object{
					{"properties": object{"action": object{"const": "assign"}}, "required": []string{"owner"}, "maxProperties": 2},
					{"properties": object{"action": object{"const": "except"}}, "required": []string{"reason", "expiresAt"}, "maxProperties": 3},
					{"properties": object{"action": object{"enum": []string{"acknowledge", "reopen"}}}, "maxProperties": 1},
				}
			}
			if o.path == "/v1/observations" {
				schema["oneOf"] = []object{
					{"properties": object{"outcome": object{"const": "gap"}}, "required": []string{"gapReason"}, "maxProperties": 8},
					{"properties": object{"outcome": object{"enum": []string{"pass", "fail"}}}, "required": []string{"evidenceRef", "expiresAt"}, "not": object{"required": []string{"gapReason"}}, "maxProperties": 10},
				}
			}
			required := []string{}
			for _, f := range strings.Fields(o.body) {
				k, v := field(f)
				props[k] = v
				if strings.HasPrefix(f, "*") {
					required = append(required, k)
				}
			}
			if len(required) > 0 {
				schema["required"] = required
			}
			if o.path == "/v1/observations/website" {
				websiteSchema(schema, props)
			}
			op["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": schema}}}
		}
	}
	return object{"openapi": "3.1.0", "info": object{"title": "pninefive developer API", "version": "1.0.0", "description": "Use a scoped developer key. Times are Unix milliseconds. Writes require independent opt-in scopes. Browser admin, agent and legacy-only operations are excluded."}, "servers": []object{{"url": "https://pninefive.xyz"}}, "paths": paths, "security": []object{{"developerKey": []string{}}}, "components": object{"securitySchemes": object{"developerKey": object{"type": "http", "scheme": "bearer"}}}}
}
func OpenAPI(w http.ResponseWriter, r *http.Request) { apihttp.JSON(w, 200, specification()) }
