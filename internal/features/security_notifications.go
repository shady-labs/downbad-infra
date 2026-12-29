package features

import (
	"net/url"
	"strings"
	"time"
)

// Only members explicitly opt existing, workspace-wide webhooks into a
// single environment. No key, observation writer or admin visit can route.
func (q *request) securityNotifications(actor string) (result, error) {
	if !strings.HasPrefix(actor, "user:") || len(actor) == len("user:") {
		return result{}, missing
	}
	if q.err != nil {
		return result{}, q.err
	}
	if q.method != "DELETE" && q.r.URL.RawQuery != "" {
		return result{}, bad("Unexpected query parameters.")
	}
	switch q.method {
	case "GET":
		routes, err := q.all(`SELECT subscription AS "subscriptionId",environment,minimum_severity AS "minimumSeverity",created
			FROM overline.security_notification_routes WHERE workspace=$1 ORDER BY subscription`)
		if err != nil {
			return result{}, err
		}
		history, err := q.all(`SELECT id AS "deliveryId",subscription AS "subscriptionId",finding_id AS "findingId",
			revision,kind,severity,created,state,attempts FROM overline.security_notifications
			WHERE workspace=$1 AND created<=$2 ORDER BY created DESC,id LIMIT 100`, time.Now().UnixMilli())
		return ok(object{"routes": routes, "history": history}), err
	case "POST":
		id, _ := q.values["subscriptionId"].(string)
		env, _ := q.values["environment"].(string)
		minimum, _ := q.values["minimumSeverity"].(string)
		if len(q.values) != 3 || !observationUUID(id) || !environmentName.MatchString(env) || (minimum != "medium" && minimum != "high") {
			return result{}, bad("Choose a webhook ID, environment and minimum severity (medium or high).")
		}
		if err := q.lockSecurityWebhook(id, actor); err != nil {
			return result{}, err
		}
		tag, err := q.tx.Exec(q.ctx, `INSERT INTO overline.security_notification_routes
			(workspace,subscription,environment,minimum_severity,actor,created)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, q.slug, id, env, minimum, actor, time.Now().UnixMilli())
		if err != nil {
			return result{}, err
		}
		if tag.RowsAffected() == 0 {
			return result{}, &Error{409, "Remove the existing security route before changing it."}
		}
		return result{201, object{"subscriptionId": id, "environment": env, "minimumSeverity": minimum}}, nil
	case "DELETE":
		params, err := url.ParseQuery(q.r.URL.RawQuery)
		id := params.Get("subscriptionId")
		if err != nil || len(params) != 1 || len(params["subscriptionId"]) != 1 || !observationUUID(id) {
			return result{}, bad("Choose one webhook ID.")
		}
		if err := q.lockSecurityWebhook(id, actor); err != nil {
			return result{}, err
		}
		return result{204, nil}, q.changed(`DELETE FROM overline.security_notification_routes WHERE workspace=$1 AND subscription=$2`, id)
	}
	return result{}, missing
}

func (q *request) lockSecurityWebhook(id, actor string) error {
	if err := q.row(`SELECT id FROM overline.subscriptions WHERE workspace=$1 AND id=$2 AND enabled AND monitor IS NULL FOR UPDATE`, id).Scan(&id); err != nil {
		return err
	}
	// The subscription lock may have waited behind another edit. Hold a fresh
	// membership and suspension check through the write.
	var member string
	return q.row(`SELECT m.user_id FROM overline.app_members m JOIN overline.app_users u ON u.id=m.user_id
		WHERE m.workspace=$1 AND m.user_id=$2 AND NOT u.suspended FOR SHARE OF m,u`, strings.TrimPrefix(actor, "user:")).Scan(&member)
}
