package githubimport

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/features/deployment"
)

func Hook(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	w.WriteHeader(configured().receive(r, pool))
}

// An authenticated delivery only schedules reconciliation. Never adopt URLs,
// account permissions, branch names or success claims from a delivery.
func (c config) receive(r *http.Request, pool *pgxpool.Pool) int {
	if r.Method != "POST" || c.Provider == nil {
		return 404
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return 413
	}
	if !deployment.VerifyGitHubSignature(r.Header, data, c.webhook) {
		return 403
	}
	delivery := r.Header.Get("X-GitHub-Delivery")
	if uuid.Validate(delivery) != nil || len(r.Header.Values("X-GitHub-Delivery")) != 1 {
		return 400
	}
	var event struct{ Installation, Repository struct{ ID int64 } }
	if json.Unmarshal(data, &event) != nil {
		return 400
	}
	switch r.Header.Get("X-GitHub-Event") {
	case "ping":
		return 204
	case "installation", "installation_repositories", "deployment", "pull_request", "deployment_status":
	default:
		return 204
	}
	if event.Installation.ID <= 0 {
		return 400
	}
	sum := sha256.Sum256(data)
	now := time.Now().UnixMilli()
	status := 202
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "INSERT INTO overline.github_deliveries(delivery,digest,received) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", delivery, sum[:], now)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			status = 409
			return nil
		}
		_, e = tx.Exec(ctx, `UPDATE overline.github_imports SET due=$3 WHERE installation=$1 AND (repo=$2 OR $2=0)
 AND ($5 OR workspace=ANY($4::text[])) AND due>$3 AND state IN ('review','deployment','manual')`, event.Installation.ID, event.Repository.ID, now, c.allowed, c.allWorkspaces())
		return e
	})
	if err != nil {
		return 503
	}
	return status
}

// Reserve one job at a time, never delay the regular monitoring cycle for a
// backlog. A lost reservation can retry after its bounded lease.
func Tick(ctx context.Context, pool *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	configured().tick(ctx, pool)
}
func (c config) tick(ctx context.Context, pool *pgxpool.Pool) {
	if c.Provider == nil {
		return
	}
	var w, a, id string
	now := time.Now().UnixMilli()
	err := pool.QueryRow(ctx, `UPDATE overline.github_imports SET due=$2 WHERE id=(
 SELECT id FROM overline.github_imports WHERE due<=$1 AND ($4 OR workspace=ANY($3::text[])) ORDER BY due LIMIT 1 FOR UPDATE SKIP LOCKED
 ) RETURNING workspace,actor,id::text`, now, now+300000, c.allowed, c.allWorkspaces()).Scan(&w, &a, &id)
	if err == nil {
		_, _ = c.run(ctx, pool, w, a, "", input{Action: "tick", ID: id})
	}
}
