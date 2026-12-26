package identity

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
)

// Both capabilities are cookie-free and consumed only by an explicit decision.
// Legacy verification clients post just the token. The other operations always
// carry an action, so an older API rejects them without consuming a proof.
func (h *handler) confirmEmail(w http.ResponseWriter, r *http.Request) error {
	if r.Method != "POST" || r.URL.RawQuery != "" || len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Origin")) != 1 {
		return missing
	}
	raw, err := requestBody(r, 256)
	if err != nil {
		return err
	}
	var data map[string]string
	invalid := fail(400, "This link is invalid or no longer available.")
	if json.Unmarshal(raw, &data) != nil || !validToken.MatchString(data["token"]) {
		return invalid
	}
	action, hasAction := data["action"]
	if hasAction && (len(data) != 2 || (action != "preview" && action != "preview-stop" && action != "stop")) || !hasAction && len(data) != 1 {
		return invalid
	}
	key := digest(data["token"])
	ctx := r.Context()
	now := time.Now().UnixMilli()
	switch action {
	case "preview", "preview-stop":
		var workspace, name, address string
		filter := "NOT r.verified AND r.stopped_at IS NULL AND r.expires>$2 AND r.token_hash=$1"
		args := []any{key, now}
		if action == "preview-stop" {
			filter = "r.verified AND r.stop_hash=$1"
			args = args[:1]
		}
		err = h.pool.QueryRow(ctx, "SELECT w.slug,w.name,r.email FROM overline.email_recipients r JOIN overline.workspaces w ON w.slug=r.workspace WHERE "+filter, args...).Scan(&workspace, &name, &address)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid
		}
		if err != nil {
			return err
		}
		local, domain, _ := strings.Cut(address, "@")
		prefix := ""
		if len(local) > 1 {
			prefix = local[:1]
		}
		apihttp.DashboardJSON(w, 200, object{"workspace": name, "slug": workspace, "address": prefix + "•••@" + domain})
		return nil
	case "stop":
		err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
			// Use the same workspace-first lock order as rule edits.
			var slug, id string
			err := tx.QueryRow(ctx, "SELECT w.slug FROM overline.workspaces w JOIN overline.email_recipients r ON w.slug=r.workspace WHERE r.verified AND r.stop_hash=$1 FOR NO KEY UPDATE OF w", key).Scan(&slug)
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, "UPDATE overline.email_recipients SET verified=false,stop_hash=NULL,stopped_at=$3 WHERE workspace=$1 AND verified AND stop_hash=$2 RETURNING id", slug, key, now).Scan(&id)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "UPDATE overline.email_outbox SET state='cancelled',lease=NULL,lease_until=NULL,detail='Recipient opted out' WHERE workspace=$1 AND recipient=$2 AND state='queued'", slug, id)
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid
		}
		if err != nil {
			return err
		}
	default:
		tag, err := h.pool.Exec(ctx, "UPDATE overline.email_recipients SET verified=true,token_hash=NULL,expires=NULL WHERE NOT verified AND stopped_at IS NULL AND token_hash=$1 AND expires>$2", key, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return invalid
		}
	}
	apihttp.DashboardJSON(w, 200, object{"ok": true})
	return nil
}
