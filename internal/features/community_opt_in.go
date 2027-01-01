package features

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/monitorapi"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

// Developer credentials and God Mode visits use the older monitor entry.
func ServeDashboardMonitors(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, workspace, user string) {
	canonical := r.Clone(r.Context())
	canonical.URL.Path = "/v1/" + strings.TrimPrefix(r.URL.EscapedPath(), "/app/api/")
	canonical.URL.RawPath = ""
	if r.Method == http.MethodGet {
		monitorapi.ServeScopedRead(w, canonical, postgres.ScopedMonitorReads(pool, workspace), user)
		return
	}
	q := request{slug: workspace, method: r.Method, path: canonical.URL.Path, r: canonical}
	q.serve(w, pool, "monitors", "user:"+user)
}

func (q *request) requireDelhiOwner(actor string) error {
	if !strings.HasPrefix(actor, "user:") || len(q.r.Header.Values("Authorization")) != 0 ||
		len(q.r.Header.Values("X-Downbad-Workspace")) != 1 || q.r.Header.Get("X-Downbad-Workspace") != q.slug {
		return &Error{403, "Use the current project owner session."}
	}
	var allowed bool
	err := q.row(`SELECT EXISTS(SELECT FROM overline.workspaces w
 JOIN overline.organization_members o ON o.organization=w.organization AND o.user_id=$2 AND o.role='owner'
 JOIN overline.app_members m ON m.workspace=w.slug AND m.user_id=o.user_id
 JOIN overline.app_users u ON u.id=o.user_id AND NOT u.suspended
 WHERE w.slug=$1 FOR SHARE OF w,o,m,u)`, strings.TrimPrefix(actor, "user:")).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return &Error{403, "A project owner must change community probe settings."}
	}
	return nil
}

func (q *request) delhiOptIn(actor string) (result, error) {
	if q.method != http.MethodPost || q.r.URL.RawQuery != "" {
		return result{}, missing
	}
	if q.err != nil {
		return result{}, q.err
	}
	enabled, okValue := q.values["enabled"].(bool)
	if !okValue || len(q.values) != 1 {
		return result{}, bad("Choose whether to allow Delhi beta diagnostics.")
	}
	if err := q.requireDelhiOwner(actor); err != nil {
		return result{}, err
	}
	err := q.changed(`UPDATE overline.community_customer_project
 SET enabled=$2,revision=CASE WHEN enabled<>$2 THEN gen_random_uuid() ELSE revision END
 WHERE workspace=$1 AND ($2=false OR verified_until>extract(epoch FROM now()))`, enabled)
	if err != nil {
		return result{}, err
	}
	if !enabled {
		if err = q.exec("UPDATE overline.monitors SET delhi_community=false WHERE workspace=$1 AND delhi_community"); err != nil {
			return result{}, err
		}
	}
	return ok(object{"enabled": enabled}), nil
}

func (q *request) selectDelhi(actor, id string, item object) error {
	raw, exists := q.values["delhiCommunity"]
	if !exists {
		return nil
	}
	enabled, valid := raw.(bool)
	if !valid || item["type"] != "http" {
		return bad("Delhi beta applies to a verified HTTPS monitor.")
	}
	if err := q.requireDelhiOwner(actor); err != nil {
		return err
	}
	err := q.changed(`UPDATE overline.monitors SET delhi_community=$3 WHERE workspace=$1 AND id=$2
 AND ($3=false OR EXISTS(SELECT FROM overline.community_customer_project p WHERE p.workspace=$1 AND p.enabled
    AND p.endpoint=overline.monitors.target AND p.verified_until>extract(epoch FROM now())))`, id, enabled)
	if err == missing {
		return &Error{409, "Choose the verified endpoint and opt in to Delhi beta first."}
	}
	if err != nil {
		return err
	}
	item["delhiCommunity"] = enabled
	return nil
}
