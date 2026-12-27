// Operator tool, never linked into the public CLI. Requires a verified database
// connection. Device identifiers are read from stdin, invitations go to a new
// owner-only file. Do not redirect either through CI logs.
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/shady-labs/cockblock-api/internal/community"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func main() {
	if !run(os.Args[1:]) {
		fmt.Fprintln(os.Stderr, "No confirmed change. Check the private pilot state before retrying.")
		os.Exit(1)
	}
}
func run(args []string) bool {
	if len(args) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, os.Getenv("OVERLINE_DATABASE_URL"), os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		return false
	}
	defer db.Close()
	p := community.New(db.Pool())
	switch args[0] {
	case "invite":
		if len(args) != 3 || runtime.GOOS == "windows" {
			return false
		}
		stop, err := time.Parse(time.RFC3339, args[1])
		if err != nil {
			return false
		}
		input := bufio.NewScanner(os.Stdin)
		if !input.Scan() {
			return false
		}
		file, err := os.OpenFile(args[2], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return false
		}
		code, err := p.Invite(ctx, input.Text(), stop)
		if err != nil {
			file.Close()
			os.Remove(args[2])
			return false
		}
		_, err = file.WriteString(code)
		if closeErr := file.Close(); err != nil || closeErr != nil {
			os.Remove(args[2])
			_ = p.Control(ctx, "stop")
			return false
		}
		fmt.Println("Private invitation saved. Expires in 15 minutes.")
		return true
	case "status":
		if len(args) != 1 {
			return false
		}
		var enabled bool
		var state string
		var stop, issued, accepted, failed, missing, refused int64
		err = db.Pool().QueryRow(ctx, `SELECT enabled,coalesce(state,'empty'),coalesce(stop_at,0),refused,
  (SELECT count(*) FROM overline.community_jobs),
  (SELECT count(*) FROM overline.community_jobs WHERE measured IS NOT NULL),
  (SELECT count(*) FROM overline.community_jobs WHERE status<>200),
  (SELECT count(*) FROM overline.community_jobs WHERE measured IS NULL AND (cancelled OR issued+45 <= $1))
  FROM overline.community_gate LEFT JOIN overline.community_host USING(slot)`, time.Now().Unix()).Scan(&enabled, &state, &stop, &refused, &issued, &accepted, &failed, &missing)
		if err != nil {
			return false
		}
		fmt.Printf("Gate %t · state %s · stop epoch %d · issued %d · accepted %d · failed %d · expired or cancelled %d · refused (all trials) %d\n", enabled, state, stop, issued, accepted, failed, missing, refused)
		return true
	case "stop", "quarantine", "delete":
		if len(args) != 1 || p.Control(ctx, args[0]) != nil {
			return false
		}
		fmt.Println("Pilot action committed.", args[0])
		return true
	}
	return false
}
