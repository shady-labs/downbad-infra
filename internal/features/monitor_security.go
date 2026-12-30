package features

import "strings"

// Only a current member can opt a scheduled HTTP monitor out or back in.
// Source identities, checks and rollout policy remain worker-owned.
func (q *request) monitorSecurity(actor string) (result, error) {
	if q.method != "POST" || !strings.HasPrefix(actor, "user:") {
		return result{}, missing
	}
	if q.err != nil {
		return result{}, q.err
	}
	id, _ := q.values["monitorId"].(string)
	enabled, valid := q.values["enabled"].(bool)
	if !valid || len(q.values) != 2 || !observationUUID(id) || q.r.URL.RawQuery != "" {
		return result{}, bad("Choose a monitor and whether website checks are enabled.")
	}
	err := q.changed(`UPDATE overline.monitors SET website_enabled=$3
 WHERE workspace=$1 AND id=$2 AND kind='http' AND EXISTS
   (SELECT FROM overline.app_members m JOIN overline.app_users u ON u.id=m.user_id
    WHERE m.workspace=$1 AND m.user_id=$4 AND NOT u.suspended FOR SHARE OF m,u)`,
		id, enabled, strings.TrimPrefix(actor, "user:"))
	return ok(object{"monitorId": id, "enabled": enabled}), err
}
