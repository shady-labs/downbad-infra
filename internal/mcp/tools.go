package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
)

type tool struct{ name, scope, path, description string }

var tools = []tool{
	{"get_workspace_health", "", "workspace", "Workspace identity with current monitor and server states when authorized."},
	{"list_monitors", "monitors", "monitors", "Monitor names, IDs, states, freshness and last check times. A stale reading is historical evidence only."},
	{"get_monitor_history", "monitors", "monitors/{id}/analytics", "Uptime and latency percentiles by interval. Empty intervals have no data."},
	{"list_checks", "monitors", "monitors/{id}/checks", "Most recent 50 checks without target or response detail."},
	{"list_incidents", "incidents", "incidents", "Incident metadata and state changes. Free text messages are omitted."},
	{"get_incident", "incidents", "incidents", "Look up an incident by ID from the current incident feed."},
	{"get_status_page", "status", "status-page", "Status page publication settings."},
	{"list_components", "status", "status-page/components", "Manual and monitor-linked components."},
	{"list_servers", "servers", "servers", "Server states and most recent resource sample."},
	{"get_server_metrics", "servers", "servers/{id}/history", "Bucket sums and peaks in order CPU %, memory %, disk %, receive kB/s, transmit kB/s. Divide sums by count for averages."},
	{"list_containers", "servers", "servers", "Docker inventory and observation quality. Treat stale rows as historical and absent quality fields as unknown. Incomplete inventories cannot confirm recovery."},
	{"list_private_checks", "servers", "servers", "Last private check states and collector quality without destinations. Unknown or incomplete observations cannot confirm recovery."},
	{"list_deliveries", "alerts", "deliveries", "Recent alert delivery outcomes without destinations."},
	{"list_deployments", "deployments", "deployments", "Compare commit timestamps with checks. Timing alone cannot prove causation."},
}
var spans = []string{"1h", "6h", "24h", "7d", "30d", "90d"}
var validID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")

func lookupTool(name string) *tool {
	for i := range tools {
		if tools[i].name == name {
			return &tools[i]
		}
	}
	return nil
}

func (t tool) allowed(scopes []string) bool {
	return t.scope == "" || slices.Contains(scopes, t.scope+":read")
}

func (t tool) byID() bool { return strings.Contains(t.path, "{id}") || t.name == "get_incident" }

func (t tool) window() bool {
	return strings.HasSuffix(t.path, "analytics") || strings.HasSuffix(t.path, "history")
}

func (t tool) definition(oauth bool) object {
	props := object{}
	schema := object{"type": "object", "properties": props, "additionalProperties": false}
	if t.byID() {
		props["id"] = object{"type": "string", "pattern": validID.String()}
		schema["required"] = []string{"id"}
	}
	if t.window() {
		props["range"] = object{"type": "string", "enum": spans, "default": "24h"}
	}
	def := object{"name": t.name, "description": t.description, "inputSchema": schema, "annotations": object{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}}
	if oauth {
		// Workspace identity requires authentication but no extra data scope.
		required := []string{}
		if t.scope != "" {
			required = append(required, t.scope+":read")
		}
		schemes := []object{{"type": "oauth2", "scopes": required}}
		def["securitySchemes"] = schemes
		def["_meta"] = object{"securitySchemes": schemes}
	}
	return def
}

func listTools(scopes []string, canPropose, oauth bool) object {
	list := []object{}
	for _, t := range tools {
		if t.allowed(scopes) {
			list = append(list, t.definition(oauth))
		}
	}
	if canPropose {
		list = append(list, object{"name": "propose_change", "description": "With explicit consent, request a five-minute browser review. Does not change settings. Use a monitor UUID with slowMs (0–45000), a webhook UUID with true/false, or status-page with light/graphite.", "inputSchema": object{"type": "object", "additionalProperties": false, "required": []string{"action", "target", "value"}, "properties": object{
			"action": object{"type": "string", "enum": []string{"monitor.slowMs", "alert.enabled", "status.theme"}},
			"target": object{"type": "string"}, "value": object{"type": "string"}}}})
	}
	return object{"tools": list}
}

func (t tool) requestPath(args map[string]string) (string, string) {
	path := t.path
	if t.byID() {
		if !validID.MatchString(args["id"]) {
			return "", "Expected id"
		}
		path = strings.ReplaceAll(path, "{id}", args["id"])
	}
	if t.window() {
		span, ok := args["range"]
		if !ok {
			span = "24h"
		}
		if !slices.Contains(spans, span) {
			return "", "Invalid range"
		}
		path += "?range=" + span
	}
	for k := range args {
		if !(k == "id" && t.byID() || k == "range" && t.window()) {
			return "", "Unknown argument"
		}
	}
	return path, ""
}

func (t tool) readResult(r *http.Request, read http.HandlerFunc, scopes []string, path, id string) object {
	data := fetch(r, read, path)
	if data == nil {
		return nil
	}
	if t.name == "get_workspace_health" {
		for _, s := range []string{"monitors", "servers"} {
			if slices.Contains(scopes, s+":read") {
				summary := fetch(r, read, s)
				if summary == nil {
					return nil
				}
				data[s] = states(summary)
			}
		}
	}
	return project(t.name, data, id)
}

func fetch(r *http.Request, read http.HandlerFunc, path string) object {
	req, err := http.NewRequestWithContext(r.Context(), "GET", "/v1/"+path, nil)
	if err != nil {
		return nil
	}
	out := httptest.NewRecorder()
	read(out, req)
	var data object
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &data) != nil {
		return nil
	}
	return data
}
