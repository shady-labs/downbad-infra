package identity

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/community"
)

func (h *handler) communityApplication(w http.ResponseWriter, r *http.Request, token string) error {
	if r.Method != http.MethodGet && r.Method != http.MethodPost || r.URL.RawQuery != "" ||
		len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("X-Downbad-Workspace")) != 0 {
		return missing
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	pilot := community.New(h.pool)
	if h.origin != community.Origin {
		if r.Method == http.MethodPost {
			return missing
		}
		apihttp.DashboardJSON(w, 200, community.ContributorView{State: "none"})
		return nil
	}
	var command []byte
	var err error
	if r.Method == http.MethodPost {
		if token == "" {
			return signedOut
		}
		command, err = requestBody(r, 1024)
		if err != nil {
			return err
		}
	}
	body := pilot.ApplicationStatus("")
	if token != "" {
		err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
			var user string
			query := `SELECT s.user_id FROM overline.app_sessions s JOIN overline.app_users u
 ON u.id=s.user_id AND NOT u.suspended WHERE s.token_hash=$1 AND s.expires>$2`
			if command != nil {
				query += " FOR SHARE OF s,u"
			}
			err := tx.QueryRow(r.Context(), query, digest(token), time.Now().UnixMilli()).Scan(&user)
			if errors.Is(err, pgx.ErrNoRows) {
				if command != nil {
					return signedOut
				}
				return nil
			}
			if err != nil {
				return err
			}
			body, err = pilot.Application(r.Context(), tx, user, command)
			return err
		})
		if err != nil {
			return communityApplicationError(err)
		}
	}
	apihttp.DashboardJSON(w, 200, body)
	return nil
}

func communityApplicationError(err error) error {
	switch {
	case errors.Is(err, community.ErrInput):
		return fail(400, "Check the probe details and try again.")
	case errors.Is(err, community.ErrApplicationsClosed):
		return fail(409, "Community probe applications are closed.")
	case errors.Is(err, community.ErrApplicationsCapacity):
		return fail(429, "Community probe applications are at capacity. Try again later.")
	case errors.Is(err, community.ErrTransition):
		return fail(409, "This probe action is unavailable. Refresh and try again.")
	default:
		return err
	}
}
