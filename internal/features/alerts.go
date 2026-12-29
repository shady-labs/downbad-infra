package features

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var subscriptionRoute = regexp.MustCompile(`^/v1/webhooks/([a-f0-9-]+)(/test)?$`)

const subscriptionFields = "id,name,monitor,event,enabled,created"

// Only the authenticated dashboard can edit a destination in place. Bearer
// clients retain their existing response and enable/disable contract.
func ServeDashboardWebhooks(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, slug string) {
	serveResource(w, r, pool, slug, "dashboard-webhooks")
}

var staleRule = &Error{409, "This alert changed. Reopen it to review the current rule."}
var queuedRule = &Error{409, "This alert still has pending deliveries. Try again after they finish."}

// xmin changes on each committed edit, including legacy toggles. The token
// is scoped to a single rule and used only as an optimistic edit precondition.
const ruleVersion = "md5(id || ':' || xmin::text)"

func (q *request) alerts(dashboard bool) (result, error) {
	if q.path == "/v1/deliveries" && q.method == "GET" {
		return q.list(`SELECT id,subscription,event,state,attempts,created,detail
    FROM overline.outbox WHERE workspace=$1 ORDER BY created DESC LIMIT 100`)
	}
	if q.path == "/v1/webhooks" {
		switch q.method {
		case "GET":
			fields := subscriptionFields
			if dashboard {
				fields += "," + ruleVersion + " AS version"
			}
			return q.list("SELECT " + fields + " FROM overline.subscriptions WHERE workspace=$1 ORDER BY created DESC")
		case "POST":
			return q.createSubscription()
		}
	}
	m := subscriptionRoute.FindStringSubmatch(q.path)
	if m == nil || m[2] == "/test" && q.method != "POST" || m[2] == "" && q.method != "PATCH" && q.method != "DELETE" {
		return result{}, missing
	}
	id := m[1]
	_, editing := q.values["expectedVersion"]
	if q.method == "PATCH" && editing {
		if !dashboard {
			return result{}, missing
		}
		return q.editSubscription(id)
	}
	var name string
	if err := q.row("SELECT name FROM overline.subscriptions WHERE workspace=$1 AND id=$2 FOR UPDATE", id).Scan(&name); err != nil {
		return result{}, err
	}
	if m[2] == "/test" {
		return q.enqueueTest(id, name)
	}
	switch q.method {
	case "PATCH":
		enabled := q.boolean("enabled", nil)
		if q.err != nil {
			return result{}, q.err
		}
		item, err := q.one("UPDATE overline.subscriptions SET enabled=$3 WHERE workspace=$1 AND id=$2 RETURNING "+subscriptionFields, id, enabled)
		return ok(item), err
	case "DELETE":
		return result{204, nil}, q.changed("DELETE FROM overline.subscriptions WHERE workspace=$1 AND id=$2", id)
	}
	return result{}, missing
}

func (q *request) createSubscription() (result, error) {
	if q.err != nil {
		return result{}, q.err
	}
	l, err := q.limits(true)
	if err != nil {
		return result{}, err
	}
	// The hard 25-webhook cap is reported before field validation. Lower
	// workspace-specific limits are checked after the request passes validation.
	capacityErr := q.checkCapacity(l, "subscriptions")
	if capacityErr == webhookCap {
		return result{}, capacityErr
	}
	if id := q.values["monitorId"]; q.values["event"] == "infrastructure" && id != nil && id != "" && id != false && id != float64(0) {
		return result{}, bad("Infrastructure alerts apply to all servers.")
	}
	name := q.text("name", 80, nil)
	url := q.endpoint("url", nil)
	monitor := q.monitorReference()
	event := q.choice("event", q.get("event", "both"), "both", "down", "recovery", "infrastructure")
	if q.err != nil {
		return result{}, q.err
	}
	if capacityErr != nil {
		return result{}, capacityErr
	}
	item, err := q.one(`INSERT INTO overline.subscriptions (workspace,id,monitor,name,url,event,created)
  VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+subscriptionFields, uuid(), monitor, name, url, event, time.Now().UnixMilli())
	return result{201, item}, err
}

func (q *request) enqueueTest(id, name string) (result, error) {
	l, err := q.limits(false)
	if err != nil {
		return result{}, err
	}
	delay, msg := 5*time.Second, "Wait five seconds between webhook tests."
	if l.pilot {
		delay, msg = time.Minute, "Wait one minute between webhook tests."
	}
	now := time.Now().UTC()
	var recent bool
	err = q.row(`SELECT EXISTS (SELECT 1 FROM (
  SELECT subscription,event,created FROM overline.outbox WHERE workspace=$1 ORDER BY created DESC LIMIT 100
 ) deliveries WHERE subscription=$2 AND event='test' AND created>$3)`, id, now.Add(-delay).UnixMilli()).Scan(&recent)
	if err != nil {
		return result{}, err
	}
	if recent {
		return result{}, &Error{429, msg}
	}
	delivery := uuid()
	payload, err := json.Marshal(object{"detail": "Test alert", "subscription": name, "event": "test",
		"workspace": q.slug, "deliveryId": delivery, "time": now.Format("2006-01-02T15:04:05.000Z")})
	if err != nil {
		return result{}, err
	}
	err = q.exec(`INSERT INTO overline.outbox (workspace,id,subscription,event,payload,due,created)
  VALUES ($1,$2,$3,$4,$5,$6,$6)`, delivery, id, "test", string(payload), now.UnixMilli())
	return result{202, object{"deliveryId": delivery}}, err
}

func (q *request) editSubscription(id string) (result, error) {
	if q.err != nil {
		return result{}, q.err
	}
	limits, err := q.limits(true)
	if err != nil {
		return result{}, err
	}
	if !limits.webhookSignup {
		return result{}, &Error{403, "Webhook editing is disabled."}
	}
	var version string
	if err := q.row("SELECT "+ruleVersion+" FROM overline.subscriptions WHERE workspace=$1 AND id=$2 FOR UPDATE", id).Scan(&version); err != nil {
		return result{}, err
	}
	if q.values["expectedVersion"] != version {
		return result{}, staleRule
	}
	if _, ok := q.values["monitorId"]; !ok || len(q.values) != 5 {
		return result{}, bad("Review the webhook scope and destination.")
	}
	name := q.text("name", 80, nil)
	url := q.endpoint("url", nil)
	event := q.choice("event", q.values["event"], "both", "down", "recovery", "infrastructure")
	monitor := q.monitorReference()
	if q.err != nil {
		return result{}, q.err
	}
	if event == "infrastructure" && monitor != nil {
		return result{}, bad("Infrastructure alerts apply to all servers.")
	}
	var secured, pending bool
	if err := q.row(`SELECT EXISTS(SELECT FROM overline.security_notification_routes WHERE workspace=$1 AND subscription=$2),
 EXISTS(SELECT FROM overline.outbox WHERE workspace=$1 AND subscription=$2 AND state='queued')`, id).Scan(&secured, &pending); err != nil {
		return result{}, err
	}
	if secured {
		return result{}, &Error{409, "Remove the security notification route before editing this webhook."}
	}
	if pending {
		return result{}, queuedRule
	}
	if event != "infrastructure" {
		if err := q.exec("DELETE FROM overline.infrastructure_alerts WHERE workspace=$1 AND subscription=$2", id); err != nil {
			return result{}, err
		}
	}
	item, err := q.one("UPDATE overline.subscriptions SET name=$3,url=$4,monitor=$5,event=$6 WHERE workspace=$1 AND id=$2 RETURNING "+subscriptionFields, id, name, url, monitor, event)
	return ok(item), err
}
