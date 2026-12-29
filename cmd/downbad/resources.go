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

var resourceID = regexp.MustCompile(`^[a-f0-9-]{1,64}$`)

func (c *client) status() (any, error) {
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
}

func parseFlags(f *flag.FlagSet, args []string) bool {
	return f.Parse(args) == nil && f.NArg() == 0
}

func (c *client) resourceCommand(args []string) (any, error) {
	if len(args) < 3 {
		return nil, usage
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	if args[0] == "findings" {
		return c.finding(f, args)
	}
	switch args[0] + " " + args[1] {
	case "observations list":
		if len(args) != 3 || !resourceID.MatchString(args[2]) {
			return nil, usage
		}
		return c.get("/v1/observations?assetId=" + args[2])
	case "assets record", "observations record":
		if len(args) != 3 {
			return nil, usage
		}
		return c.record(args[0], args[2])
	case "monitors create":
		u, err := url.Parse(args[2])
		if err != nil || u.Hostname() == "" {
			return nil, usage
		}
		name := f.String("name", u.Hostname(), "")
		interval := f.String("interval", "120s", "")
		if !parseFlags(f, args[3:]) {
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
		if !resourceID.MatchString(args[2]) || !parseFlags(f, args[3:]) || !slices.Contains([]string{"1h", "6h", "24h", "7d", "30d", "90d"}, *span) {
			return nil, usage
		}
		return c.get("/v1/monitors/" + args[2] + "/analytics?range=" + *span)
	case "servers inspect":
		if len(args) != 3 {
			return nil, usage
		}
		return c.inspectServer(args[2])
	case "incidents create":
		title := f.String("title", "", "")
		message := f.String("message", "", "")
		impact := f.String("impact", "minor", "")
		if !parseFlags(f, args[2:]) || *title == "" || *message == "" || !slices.Contains([]string{"minor", "major", "maintenance"}, *impact) {
			return nil, usage
		}
		return c.request("POST", "/v1/incidents", object{"title": *title, "message": *message, "impact": *impact, "state": "investigating", "published": false})
	case "deployments record":
		env := f.String("environment", "", "")
		commit := f.String("commit", "", "")
		if !parseFlags(f, args[2:]) || *env == "" || *commit == "" {
			return nil, usage
		}
		return c.request("POST", "/v1/deployments", object{"environment": *env, "commit": *commit})
	}
	return nil, usage
}

func (c *client) finding(f *flag.FlagSet, args []string) (any, error) {
	if args[1] == "list" {
		after := f.String("after", "", "")
		if !parseFlags(f, args[2:]) || !resourceID.MatchString(*after) {
			return nil, usage
		}
		return c.get("/v1/findings?after=" + *after)
	}
	if !resourceID.MatchString(args[2]) {
		return nil, usage
	}
	path := "/v1/findings/" + args[2]
	body := object{"action": args[1]}
	switch args[1] {
	case "except":
		reason, until := f.String("reason", "", ""), f.String("until", "", "")
		if !parseFlags(f, args[3:]) || strings.TrimSpace(*reason) == "" {
			return nil, usage
		}
		expiry, err := time.Parse(time.RFC3339, *until)
		if err != nil {
			return nil, usage
		}
		body["reason"], body["expiresAt"] = *reason, expiry.UnixMilli()
	case "assign":
		owner := f.String("owner", "", "")
		if !parseFlags(f, args[3:]) || strings.TrimSpace(*owner) == "" {
			return nil, usage
		}
		body["owner"] = *owner
	case "inspect", "acknowledge", "reopen":
		if len(args) != 3 {
			return nil, usage
		}
		if args[1] == "inspect" {
			return c.get(path)
		}
	default:
		return nil, usage
	}
	return c.request("PATCH", path, body)
}

func (c *client) record(resource, path string) (any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open JSON record")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 32769))
	var snapshot object
	if err != nil || len(data) > 32768 || json.Unmarshal(data, &snapshot) != nil || snapshot == nil {
		return nil, errors.New("expected one JSON object up to 32 KiB")
	}
	return c.request("POST", "/v1/"+resource, snapshot)
}

func (c *client) inspectServer(id string) (any, error) {
	servers, err := c.list("/v1/servers")
	if err != nil {
		return nil, err
	}
	for _, s := range servers {
		if s["id"] == id {
			return s, nil
		}
	}
	return nil, errors.New("unknown server ID")
}
