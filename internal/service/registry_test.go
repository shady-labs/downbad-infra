package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/brand"
)

type registryManifest struct {
	Schema                                        string `json:"$schema"`
	Name, Title, Description, Version, WebsiteURL string
	Repository                                    struct{ URL, Source string }
	Remotes                                       []struct {
		Type, URL string
		Headers   []struct {
			Name, Description    string
			IsSecret, IsRequired bool
		}
	}
	Metadata map[string]struct{ Support, Privacy string } `json:"_meta"`
}

func readRegistry(t *testing.T) registryManifest {
	t.Helper()
	file, err := os.Open("../../server.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	// Reject new inputs, embedded header values and defaults until reviewed.
	decoder.DisallowUnknownFields()
	var m registryManifest
	if err := decoder.Decode(&m); err != nil {
		t.Fatal(err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		t.Fatal("unexpected trailing JSON")
	}
	if len(m.Remotes) != 1 || m.Remotes[0].Type != "streamable-http" || m.Remotes[0].URL != brand.Public+"/mcp" || len(m.Remotes[0].Headers) != 1 {
		t.Fatal("expected one canonical remote and one client-supplied header")
	}
	h := m.Remotes[0].Headers[0]
	if h.Name != "Authorization" || !h.IsSecret || !h.IsRequired || !strings.Contains(h.Description, "Bearer") || !strings.Contains(h.Description, "monitors:read") {
		t.Fatal("registry clients need a private read-only bearer key")
	}
	return m
}

func TestRegistryMetadata(t *testing.T) {
	m := readRegistry(t)
	const repo = "https://github.com/shady-labs/downbad-infra"
	if m.Schema != "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json" || m.Name != "xyz.pninefive/mcp" || m.Title != "pninefive" || m.Version == "" || m.Description == "" || m.WebsiteURL != brand.Public+"/docs#mcp" || m.Repository.URL != repo || m.Repository.Source != "github" {
		t.Fatal("check registry identity, repository and documentation")
	}
	meta := m.Metadata["io.modelcontextprotocol.registry/publisher-provided"]
	if len(m.Metadata) != 1 || meta.Support != repo+"/issues" || meta.Privacy != repo+"/blob/master/docs/mcp-registry.md#privacy" {
		t.Fatal("check registry support and privacy links")
	}
}

func checkRegistry(f developerFixture, owner, other, session, monitorID string) {
	t := f.t
	m := readRegistry(t)
	remote := m.Remotes[0]
	const keys = "/app/api/developers"
	var issued struct {
		Token string
		Key   struct{ ID string }
	}
	raw := f.request("POST", keys, session, "", `{"name":"registry","scopes":["monitors:read"],"expiresInDays":1}`, f.browser, 201, owner)
	if json.Unmarshal([]byte(raw), &issued) != nil || issued.Token == "" || issued.Key.ID == "" {
		t.Fatal("missing scoped key")
	}
	stamp := time.Now().UnixMilli()
	f.exec("UPDATE overline.monitors SET state='down',checked=$3 WHERE workspace=$1 AND id=$2", owner, monitorID, stamp)
	defer f.exec("UPDATE overline.monitors SET state='pending',checked=NULL WHERE workspace=$1 AND id=$2", owner, monitorID)

	// Replace only the host. Use a fresh TLS client without cookies or CLI state.
	server := httptest.NewTLSServer(f.router)
	defer server.Close()
	call := func(key, body string, status int) string {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), "POST", server.URL+strings.TrimPrefix(remote.URL, brand.Public), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		if key != "" {
			r.Header.Set(remote.Headers[0].Name, "Bearer "+key)
		}
		res, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("MCP status %d, want %d", res.StatusCode, status)
		}
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const init = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}`
	call("", init, 401)
	var handshake struct {
		Result struct {
			ServerInfo struct{ Title, Version string }
		}
	}
	if json.Unmarshal([]byte(call(issued.Token, init, 200)), &handshake) != nil || handshake.Result.ServerInfo.Title != m.Title || handshake.Result.ServerInfo.Version != m.Version {
		t.Fatal("registry and MCP identity diverged")
	}
	call(issued.Token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202)
	tools := call(issued.Token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, 200)
	if !strings.Contains(tools, "list_monitors") || strings.Contains(tools, "list_servers") || strings.Contains(tools, "propose_change") {
		t.Fatal("wrong tool scope")
	}
	readTool := func(id, tool string, dest any) {
		t.Helper()
		query := `{"jsonrpc":"2.0","id":"` + id + `","method":"tools/call","params":{"name":"` + tool + `","arguments":{}}}`
		answer := call(issued.Token, query, 200)
		var result struct {
			Result struct{ Content []struct{ Text string } }
		}
		if strings.Contains(answer, other) || strings.Contains(answer, "example.invalid") || json.Unmarshal([]byte(answer), &result) != nil || len(result.Result.Content) != 1 {
			t.Fatalf("unsafe or missing %s response", tool)
		}
		if json.Unmarshal([]byte(result.Result.Content[0].Text), dest) != nil {
			t.Fatalf("invalid %s result", tool)
		}
	}
	var workspace struct{ Slug string }
	readTool("3", "get_workspace_health", &workspace)
	if workspace.Slug != owner {
		t.Fatal("wrong workspace")
	}
	var list struct {
		Items []struct {
			ID, Name, Status string
			CheckedAt        int64
		}
	}
	readTool("4", "list_monitors", &list)
	if len(list.Items) != 1 {
		t.Fatal("expected one workspace monitor")
	}
	item := list.Items[0]
	if item.ID != monitorID || item.Name != owner || item.Status != "down" || item.CheckedAt != stamp {
		t.Fatal("first query must identify the down monitor and its last check")
	}
	f.request("DELETE", keys+"/"+issued.Key.ID, session, "", "", f.browser, 204, owner)
	call(issued.Token, init, 401)
}
