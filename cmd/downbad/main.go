package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

const help = `pninefive CLI • append --json for compact machine output
The downbad executable name is supported for compatibility.

  version                         Show CLI build version
  login [--write]                 Browser login (optional monitor writes)
  login --mcp [--propose]         Separate assistant login, read-only by default
  login --key                     Paste a scoped key at the hidden prompt
  mcp                             Run MCP over stdio after login --mcp
  logout [--mcp]                  Clear local credentials only.
                                  Revoke grants or keys in Integrations → Connections.
  health                          Check public API and worker readiness
  status                          Workspace and monitor counts by state
  monitors list
  monitors create URL [--name NAME] [--interval 120s]
  monitors history ID [--range 24h]
  findings list [--after ID]
  findings inspect ID
  findings acknowledge ID
  findings assign ID --owner TEAM
  findings except ID --reason TEXT --until RFC3339
  findings reopen ID
  observations list ASSET_ID      Recent history (observations:read)
  observations record FILE.json   Submit one event (asset-bound writer)
  assets list                     Show inventory and coverage (assets:read)
  assets record FILE.json         Save one inventory snapshot (assets:write)
  servers list
  servers inspect ID
  incidents list
  incidents create --title TITLE --message TEXT [--impact minor]
  status-pages list
  deployments list
  deployments record --environment NAME --commit SHA

  init                            Write a new downbad.yaml example
  validate                        Check local configuration
  plan                            Preview changes against the workspace
  apply --dry-run                 Same as plan
  apply --yes                     Apply without deleting unrelated resources
  Target changes require replace_from matching the previous URL or host.
  This clears old checks and server links and is blocked during an automatic incident.

Use DOWNBAD_TOKEN for automation and DOWNBAD_URL to select an HTTPS origin.
Read https://pninefive.xyz/source/cli/guide for examples.`

func main() {
	args := os.Args[1:]
	asJSON := slices.Contains(args, "--json")
	args = slices.DeleteFunc(args, func(a string) bool { return a == "--json" })
	if len(args) == 0 || slices.Contains(args, "--help") || args[0] == "help" {
		if asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(object{"help": help})
		} else {
			fmt.Println(help)
		}
		return
	}
	origin, err := apiOrigin()
	var result any
	if err == nil {
		c := client{origin, os.Getenv("DOWNBAD_TOKEN")}
		if len(args) == 1 && args[0] == "mcp" {
			err = c.bridge(os.Stdin, os.Stdout)
			if err == nil {
				return
			}
		} else {
			result, err = c.run(args)
		}
	}
	if err != nil {
		if asJSON {
			_ = json.NewEncoder(os.Stderr).Encode(object{"error": err.Error()})
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
	out := json.NewEncoder(os.Stdout)
	if !asJSON {
		out.SetIndent("", "  ")
	}
	if err = out.Encode(result); err != nil {
		os.Exit(1)
	}
}

var usage = errors.New("invalid command or arguments. Run downbad --help")
var resourceID = regexp.MustCompile(`^[a-f0-9-]{1,64}$`)

func (c *client) run(args []string) (any, error) {
	switch strings.Join(args, " ") {
	case "version":
		return object{"version": version}, nil
	case "login --key":
		return c.login()
	case "login":
		return c.browserLogin("cli", "read", openBrowser)
	case "login --write":
		return c.browserLogin("cli", "write", openBrowser)
	case "login --mcp":
		return c.browserLogin("mcp", "read", openBrowser)
	case "login --mcp --propose":
		return c.browserLogin("mcp", "propose", openBrowser)
	case "logout", "logout --mcp":
		path, err := credentialPath()
		if err != nil {
			return nil, err
		}
		if len(args) > 1 {
			path += ".mcp"
		}
		err = os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return object{"localKeyRemoved": true}, err
	case "health":
		return c.get("/health")
	case "status":
		ws, err := c.get("/v1/workspace")
		if err != nil {
			return nil, err
		}
		monitors, err := c.list("/v1/monitors")
		if err != nil {
			return nil, err
		}
		counts := map[string]int{}
		for _, item := range monitors {
			counts[fmt.Sprint(item["status"])]++
		}
		return object{"workspace": ws, "monitors": counts, "total": len(monitors)}, nil
	case "monitors list":
		return c.get("/v1/monitors")
	case "findings list":
		return c.get("/v1/findings")
	case "assets list":
		return c.get("/v1/assets")
	case "servers list":
		return c.get("/v1/servers")
	case "incidents list":
		return c.get("/v1/incidents")
	case "status-pages list":
		return c.get("/v1/status-page")
	case "deployments list":
		return c.get("/v1/deployments")
	case "init":
		return initConfig()
	case "validate", "plan", "apply --dry-run", "apply --yes":
		return c.configure(args[0], len(args) == 2 && args[1] == "--yes")
	}
	if len(args) < 2 {
		return nil, usage
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	valid := func(from int) bool { return f.Parse(args[from:]) == nil && f.NArg() == 0 }
	switch args[0] + " " + args[1] {
	case "findings list":
		after := f.String("after", "", "")
		if !valid(2) || !resourceID.MatchString(*after) {
			return nil, usage
		}
		return c.get("/v1/findings?after=" + *after)
	case "findings inspect", "findings acknowledge", "findings assign", "findings except", "findings reopen":
		if len(args) < 3 || !resourceID.MatchString(args[2]) {
			return nil, usage
		}
		path := "/v1/findings/" + args[2]
		body := object{"action": args[1]}
		switch args[1] {
		case "inspect":
			if len(args) != 3 {
				return nil, usage
			}
			return c.get(path)
		case "except":
			reason, until := f.String("reason", "", ""), f.String("until", "", "")
			if !valid(3) || strings.TrimSpace(*reason) == "" {
				return nil, usage
			}
			expiry, err := time.Parse(time.RFC3339, *until)
			if err != nil {
				return nil, usage
			}
			body["reason"], body["expiresAt"] = *reason, expiry.UnixMilli()
		case "assign":
			owner := f.String("owner", "", "")
			if !valid(3) || strings.TrimSpace(*owner) == "" {
				return nil, usage
			}
			body["owner"] = *owner
		default:
			if len(args) != 3 {
				return nil, usage
			}
		}
		return c.request("PATCH", path, body)
	case "observations list":
		if len(args) != 3 || !resourceID.MatchString(args[2]) {
			return nil, usage
		}
		return c.get("/v1/observations?assetId=" + args[2])
	case "assets record", "observations record":
		if len(args) != 3 {
			return nil, usage
		}
		file, err := os.Open(args[2])
		if err != nil {
			return nil, errors.New("cannot open JSON record")
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 32769))
		var snapshot object
		if err != nil || len(data) > 32768 || json.Unmarshal(data, &snapshot) != nil || snapshot == nil {
			return nil, errors.New("expected one JSON object up to 32 KiB")
		}
		return c.request("POST", "/v1/"+args[0], snapshot)
	case "monitors create":
		if len(args) < 3 {
			return nil, usage
		}
		u, err := url.Parse(args[2])
		if err != nil || u.Hostname() == "" {
			return nil, usage
		}
		name := f.String("name", u.Hostname(), "")
		interval := f.String("interval", "120s", "")
		if !valid(3) {
			return nil, usage
		}
		m := monitor{Name: *name, URL: args[2], Interval: *interval}
		body, err := m.payload()
		if err != nil {
			return nil, err
		}
		return c.request("POST", "/v1/monitors", body)
	case "monitors history":
		span := f.String("range", "24h", "")
		if len(args) < 3 || !resourceID.MatchString(args[2]) || !valid(3) || !slices.Contains([]string{"1h", "6h", "24h", "7d", "30d", "90d"}, *span) {
			return nil, usage
		}
		return c.get("/v1/monitors/" + args[2] + "/analytics?range=" + *span)
	case "servers inspect":
		if len(args) != 3 {
			return nil, usage
		}
		servers, err := c.list("/v1/servers")
		if err != nil {
			return nil, err
		}
		for _, s := range servers {
			if s["id"] == args[2] {
				return s, nil
			}
		}
		return nil, errors.New("unknown server ID")
	case "incidents create":
		title := f.String("title", "", "")
		message := f.String("message", "", "")
		impact := f.String("impact", "minor", "")
		if !valid(2) || *title == "" || *message == "" || !slices.Contains([]string{"minor", "major", "maintenance"}, *impact) {
			return nil, usage
		}
		return c.request("POST", "/v1/incidents", object{"title": *title, "message": *message, "impact": *impact, "state": "investigating", "published": false})
	case "deployments record":
		env := f.String("environment", "", "")
		commit := f.String("commit", "", "")
		if !valid(2) || *env == "" || *commit == "" {
			return nil, usage
		}
		return c.request("POST", "/v1/deployments", object{"environment": *env, "commit": *commit})
	}
	return nil, usage
}
