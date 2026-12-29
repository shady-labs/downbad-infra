package agents

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/features"
	"github.com/shady-labs/cockblock-api/internal/postgres"
	"github.com/shady-labs/cockblock-api/internal/worker"
)

const claimLifetime = 15 * time.Minute

var (
	claimKey     = regexp.MustCompile("^Bearer (ovi_[A-Za-z0-9_-]{43})$")
	reportKey    = regexp.MustCompile("^Bearer (ova_[A-Za-z0-9_-]{43})$")
	serverPath   = regexp.MustCompile(`^/v1/servers/([a-f0-9-]+)(/[a-z-]+)?$`)
	invalidToken = &features.Error{Status: 401, Message: "Invalid agent token."}
	missing      = &features.Error{Status: 404, Message: "Resource not found."}
)

func newKey(prefix string) string {
	var b [32]byte
	rand.Read(b[:])
	return prefix + base64.RawURLEncoding.EncodeToString(b[:])
}
func hash(key string) string { sum := sha256.Sum256([]byte(key)); return hex.EncodeToString(sum[:]) }

type Server struct{ Pool *pgxpool.Pool }

func (s Server) Serve(w http.ResponseWriter, r *http.Request, slug string) {
	respond(w, s.route(w, r, slug, false))
}

// Dashboard is called only after the origin, session and workspace checks.
func (s Server) Dashboard(w http.ResponseWriter, r *http.Request, slug string) {
	respond(w, s.route(w, r, slug, true))
}

func respond(w http.ResponseWriter, err error) {
	if err != nil {
		var problem *features.Error
		if !errors.As(err, &problem) {
			problem = &features.Error{Status: 500, Message: "Unexpected service error."}
		}
		if problem.Status == 401 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="overline"`)
		}
		apihttp.JSON(w, problem.Status, object{"error": problem.Message})
	}
}

func (s Server) route(w http.ResponseWriter, r *http.Request, slug string, dashboard bool) error {
	path := r.URL.EscapedPath()
	if slug == "" {
		switch {
		case path == "/v1/agent/updates":
			return s.hostUpdates(w, r)
		case path == "/v1/agent/claim" && r.Method == "POST":
			return s.claim(w, r)
		case path == "/v1/agent/report" && r.Method == "POST":
			return s.report(w, r)
		}
		return missing
	}
	if path == "/v1/servers" {
		switch r.Method {
		case "GET":
			return s.listServers(w, r, slug, dashboard)
		case "POST":
			return s.createServer(w, r, slug)
		}
		return missing
	}
	match := serverPath.FindStringSubmatch(path)
	if match == nil {
		return missing
	}
	id, action := match[1], match[2]
	switch {
	case dashboard && action == "/uptime-hint" && r.Method == "GET" && len(r.Header.Values("Authorization")) == 0:
		return s.uptimeHint(w, r, slug, id)
	case dashboard && action == "/updates" && r.Method == "POST":
		return s.savePolicy(w, r, slug, id)
	case action == "/history" && r.Method == "GET":
		return s.history(w, r, slug, id)
	case action == "/recover" && r.Method == "POST":
		return s.recoverServer(w, r, slug, id)
	case action == "" && r.Method == "DELETE":
		tag, err := s.Pool.Exec(r.Context(), "DELETE FROM overline.servers WHERE workspace=$1 AND id=$2", slug, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return missing
		}
		apihttp.JSON(w, 204, nil)
		return nil
	}
	return missing
}

func (s Server) claim(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	code := claimKey.FindStringSubmatch(r.Header.Get("Authorization"))
	denied := &features.Error{Status: 401, Message: "Invalid, expired or already used install code."}
	if code == nil {
		return denied
	}
	token := newKey("ova_")
	tag, err := s.Pool.Exec(ctx, "UPDATE overline.servers SET token_hash=$1,enrollment_digest=NULL WHERE token_hash=$2 AND created>=$3", hash(token), hash(code[1]), time.Now().Add(-claimLifetime).UnixMilli())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return denied
	}
	apihttp.Text(w, 200, token)
	return nil
}

func (s Server) history(w http.ResponseWriter, r *http.Request, slug, id string) error {
	ctx := r.Context()
	result, err := postgres.ServerHistory(ctx, s.Pool, slug, id, r.URL.Query().Get("range"))
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return err
	}
	apihttp.JSON(w, 200, result)
	return nil
}

func (s Server) recoverServer(w http.ResponseWriter, r *http.Request, slug, id string) error {
	ctx := r.Context()
	body, e := features.Body(r)
	if e != nil {
		return e
	}
	name, e := features.Text(body["expectedName"], "name", 64, false)
	if e != nil {
		return e
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM overline.servers WHERE workspace=$1 AND id=$2 AND name=$3 AND enrollment_digest=token_hash
AND created<$4 AND jsonb_array_length(history)=0`, slug, id, name, time.Now().Add(-claimLifetime).UnixMilli())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return &features.Error{Status: 409, Message: "Only an expired unclaimed install can be cleared. Refresh Infrastructure."}
	}
	apihttp.JSON(w, 204, nil)
	return nil
}

func (s Server) createServer(w http.ResponseWriter, r *http.Request, slug string) error {
	ctx := r.Context()
	body, e := features.Body(r)
	if e != nil {
		return e
	}
	name, e := features.Text(body["name"], "name", 64, false)
	if e != nil {
		return e
	}
	var id string
	prefix, field := "ova_", "token"
	if body["install"] == true {
		prefix, field = "ovi_", "code"
	}
	key := newKey(prefix)
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		id, err = Register(ctx, tx, slug, name, "", key)
		return err
	})
	if err != nil {
		return err
	}
	apihttp.JSON(w, 201, object{"id": id, "name": name, field: key})
	return nil
}

func (s Server) listServers(w http.ResponseWriter, r *http.Request, slug string, dashboard bool) error {
	ctx := r.Context()
	rows, err := s.Pool.Query(ctx, `SELECT id,name,
 CASE WHEN $3 THEN history ELSE ARRAY_TO_JSON(ARRAY(
   SELECT entry - 'interfaces' FROM jsonb_array_elements(history) WITH ORDINALITY AS samples(entry,idx) ORDER BY idx
 ))::jsonb END,created,
 CASE WHEN $3 THEN coalesce(updater_status,'{}'::jsonb) || coalesce(agent_build,'{}'::jsonb) END,
 CASE WHEN $3 THEN update_policy END,CASE
 WHEN jsonb_array_length(history)>0 THEN 'active'
 WHEN enrollment_digest=token_hash AND created<$2 THEN 'expired'
 WHEN EXISTS(SELECT FROM overline.device_requests d WHERE d.workspace=s.workspace AND d.server_id=s.id AND d.machine_progress='failed') THEN 'failed'
 WHEN enrollment_digest=token_hash THEN 'unclaimed'
 ELSE 'claimed' END FROM overline.servers s WHERE workspace=$1 ORDER BY created,id`, slug, time.Now().Add(-claimLifetime).UnixMilli(), dashboard)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (object, error) {
		var id, name, enrollment string
		var created int64
		var history []json.RawMessage
		var agent, policy object
		if err := row.Scan(&id, &name, &history, &created, &agent, &policy, &enrollment); err != nil {
			return nil, err
		}
		state, err := serverState(history, now)
		item := object{"id": id, "name": name, "history": history, "state": state, "enrollmentState": enrollment, "createdAt": created}
		if dashboard {
			item["updatePolicy"] = policy
			if len(agent) > 0 {
				item["agent"] = agent
			}
		}
		return item, err
	})
	if err != nil {
		return err
	}
	apihttp.JSON(w, 200, object{"items": items})
	return nil
}

func serverState(history []json.RawMessage, now int64) (string, error) {
	if len(history) == 0 {
		return "pending", nil
	}
	last := history[len(history)-1]
	var m struct {
		Time                                    int64
		CPU, Memory, MemoryUsed, Disk, DiskUsed float64
	}
	if err := json.Unmarshal(last, &m); err != nil {
		return "", err
	}
	if now-m.Time > 90000 {
		return "offline", nil
	}
	if m.CPU >= 90 || m.MemoryUsed/m.Memory >= .9 || m.DiskUsed/m.Disk >= .9 {
		return "warning", nil
	}
	issues, err := worker.Issues(last)
	if err != nil {
		return "", err
	}
	if len(issues) > 0 {
		return "attention", nil
	}
	return "online", nil
}
