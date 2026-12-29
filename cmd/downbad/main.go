package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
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

func (c *client) run(args []string) (any, error) {
	command := strings.Join(args, " ")
	switch command {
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
		return logout(len(args) > 1)
	case "health":
		return c.get("/health")
	case "status":
		return c.status()
	case "monitors list", "findings list", "assets list", "servers list", "incidents list", "deployments list":
		return c.get("/v1/" + strings.TrimSuffix(command, " list"))
	case "status-pages list":
		return c.get("/v1/status-page")
	case "init":
		return initConfig()
	case "validate", "plan", "apply --dry-run", "apply --yes":
		return c.configure(args[0], len(args) == 2 && args[1] == "--yes")
	}
	return c.resourceCommand(args)
}
