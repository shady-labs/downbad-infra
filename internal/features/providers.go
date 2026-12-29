package features

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/features/deployment"
)

func verifyRelease(provider string, h http.Header, data []byte, bindings []deployment.Binding, now time.Time) (string, deployment.Release, int) {
	slug, d, status := deployment.Verify(provider, h, data, bindings, now)
	if status == http.StatusOK && !validDeployment(d.Environment, d.Revision) {
		return "", deployment.Release{}, http.StatusBadRequest
	}
	return slug, d, status
}

func ProviderHook(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	var bindings []deployment.Binding
	if r.Method != "POST" || json.Unmarshal([]byte(os.Getenv("DOWNBAD_DEPLOYMENT_BINDINGS")), &bindings) != nil || len(bindings) == 0 {
		w.WriteHeader(404)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		w.WriteHeader(413)
		return
	}
	slug, d, status := verifyRelease(strings.TrimPrefix(r.URL.EscapedPath(), "/hooks/deployments/"), r.Header, data, bindings, time.Now())
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	err = pgx.BeginFunc(r.Context(), pool, func(tx pgx.Tx) error {
		q := request{ctx: r.Context(), tx: tx, slug: slug}
		if err := q.exec(`INSERT INTO overline.deployments(workspace,id,environment,commit_ref,created) VALUES($1,$2,$3,$4,$5) ON CONFLICT(workspace,id) DO NOTHING`, d.Source, d.Environment, strings.ToLower(d.Revision), d.Created); err != nil {
			return err
		}
		return q.trimReleases()
	})
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}
