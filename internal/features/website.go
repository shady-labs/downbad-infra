package features

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/shady-labs/cockblock-api/internal/website"
)

var websiteDigest = regexp.MustCompile("^[a-f0-9]{64}$")

// The source has already collected this measurement. There is no outbound
// request or target supplied to the API. Comparisons use local keyed digests.
type websiteMeasurement struct {
	event       object
	facts       object
	fingerprint string
}

func parseWebsite(values object, now int64) (websiteMeasurement, error) {
	var m websiteMeasurement
	if !inventoryFields(values, "assetId", "eventId", "observedAt", "rule", "gapReason", "expiresAt", "evidenceRef", "facts") {
		return m, bad("Send only website observation metadata and bounded measurements.")
	}
	v := input{values: values}
	rule := v.choice("rule", values["rule"], "certificate-expiry", "domain-expiry", "dns-change", "response-headers", "https-settings", "content-change")
	at := inventoryTime(&v, "observedAt", now)
	if at == nil || v.err != nil {
		return m, bad("Supply a website check and its source timestamp.")
	}
	m.event = object{"assetId": values["assetId"], "eventId": values["eventId"], "rule": rule, "ruleVersion": "website-v1", "version": 1, "observedAt": values["observedAt"]}
	if gap, ok := values["gapReason"]; ok {
		if !inventoryFields(values, "assetId", "eventId", "observedAt", "rule", "gapReason") {
			return m, bad("A missing source cannot supply measurements or evidence.")
		}
		m.event["gapReason"] = gap
		m.event["outcome"] = "gap"
		m.facts = object{}
		_, err := parseObservation(m.event, now)
		return m, err
	}
	m.event["expiresAt"] = values["expiresAt"]
	m.event["evidenceRef"] = values["evidenceRef"]
	facts, ok := values["facts"].(object)
	invalid := bad("Supply only the required measurements for this website check.")
	if !ok {
		return m, invalid
	}
	f := input{values: facts}
	pass := false
	switch rule {
	case "certificate-expiry", "domain-expiry":
		if !inventoryFields(facts, "validUntil") {
			return m, invalid
		}
		until := inventoryTime(&f, "validUntil", 253402300799999)
		if until == nil {
			return m, invalid
		}
		pass = website.Validity(*at, *until)
		m.facts = object{"validUntil": *until}
	case "https-settings":
		if !inventoryFields(facts, "tls") {
			return m, invalid
		}
		tls := f.choice("tls", facts["tls"], "none", "1.0", "1.1", "1.2", "1.3")
		pass = website.SecureTLS(tls)
		m.facts = object{"tls": tls}
	case "response-headers":
		if !inventoryFields(facts, "hsts", "csp", "noSniff") {
			return m, invalid
		}
		hsts, csp, nosniff := f.boolean("hsts", nil), f.boolean("csp", nil), f.boolean("noSniff", nil)
		pass = website.HeadersPresent(hsts, csp, nosniff)
		m.facts = object{"hsts": hsts, "csp": csp, "noSniff": nosniff}
	case "dns-change", "content-change":
		expected, _ := facts["expected"].(string)
		observed, _ := facts["observed"].(string)
		if !websiteDigest.MatchString(expected) || !websiteDigest.MatchString(observed) {
			return m, invalid
		}
		pass = expected == observed
		m.fingerprint = observed
		m.facts = object{"changed": !pass}
		if rule == "content-change" {
			if !inventoryFields(facts, "observed", "expected", "optIn", "excludedSections") || !f.boolean("optIn", nil) {
				return m, bad("Content comparison requires explicit opt-in.")
			}
			m.facts["optIn"] = true
			m.facts["excludedSections"] = f.integer("excludedSections", nil, 0, 8)
		} else if !inventoryFields(facts, "observed", "expected") {
			return m, invalid
		}
	}
	if f.err != nil {
		return m, invalid
	}
	m.event["outcome"] = "fail"
	if pass {
		m.event["outcome"] = "pass"
	}
	_, err := parseObservation(m.event, now)
	return m, err
}

func (q *request) website(keyID string) (result, error) {
	now := time.Now().UnixMilli()
	if q.method == "GET" {
		params := q.r.URL.Query()
		asset := params.Get("assetId")
		if len(params) != 1 || len(params["assetId"]) != 1 || !observationUUID(asset) {
			return result{}, bad("Choose one inventory asset.")
		}
		return q.websiteHistory(asset, now)
	}
	if q.method != "POST" {
		return result{}, missing
	}
	if q.err != nil {
		return result{}, q.err
	}
	m, err := parseWebsite(q.values, now)
	if err != nil {
		return result{}, err
	}

	// Reuse the writer lock, idempotency checks, coverage and finding transitions
	// inside this same transaction. No changes survive a rejected detail row.
	base := *q
	base.path = "/v1/observations"
	base.values = m.event
	receipt, err := base.observations(keyID)
	if err != nil {
		return result{}, err
	}
	body := receipt.body.(object)
	var website bool
	if err := q.row("SELECT kind IN ('domain','service') FROM overline.security_assets WHERE workspace=$1 AND id=$2", m.event["assetId"]).Scan(&website); err != nil {
		return result{}, err
	}
	if !website {
		return result{}, bad("Choose a domain or service asset.")
	}
	// QueryExecModeExec requires text input for an explicit jsonb cast.
	facts, err := json.Marshal(m.facts)
	if err != nil {
		return result{}, err
	}
	if receipt.status == 201 {
		err = q.exec("INSERT INTO overline.website_observations(workspace,observation_id,facts,fingerprint) VALUES ($1,$2,$3::jsonb,nullif($4,''))", body["id"], string(facts), m.fingerprint)
	} else {
		var equal bool
		err = q.row(`SELECT EXISTS(SELECT 1 FROM overline.website_observations WHERE workspace=$1 AND observation_id=$2 AND facts=$3::jsonb AND coalesce(fingerprint,'')=$4)`, body["id"], string(facts), m.fingerprint).Scan(&equal)
		if err == nil && !equal {
			return result{}, &Error{409, "The event ID already identifies another measurement."}
		}
	}
	body["outcome"] = m.event["outcome"]
	return receipt, err
}

func (q *request) websiteHistory(asset string, now int64) (result, error) {
	source, err := q.one(`SELECT id,source,source_id AS "sourceId",environment FROM overline.security_assets WHERE workspace=$1 AND id=$2 AND kind IN ('domain','service')`, asset)
	if err != nil {
		return result{}, err
	}
	items, err := q.all(`SELECT id,asset_id AS "assetId",event_id AS "eventId",rule,rule_version AS "ruleVersion",observed_at AS "observedAt",received_at AS "receivedAt",outcome,gap_reason AS "gapReason",expires_at AS "expiresAt",state,
 CASE WHEN state='available' THEN facts END AS facts,
 CASE WHEN state='available' THEN evidence_ref::text END AS "evidenceRef"
 FROM (SELECT o.*,w.facts,`+observationState+` AS state FROM overline.security_observations o
 JOIN overline.website_observations w ON w.workspace=o.workspace AND w.observation_id=o.id`+observationWriter+`
 WHERE o.workspace=$1 AND o.asset_id=$3) history ORDER BY `+observationOrder+` LIMIT 100`, now, asset)
	if err != nil {
		return result{}, err
	}
	return ok(object{"asset": source, "items": items, "asOf": now, "limits": object{"expiryWarningDays": website.WarningDays, "minimumTLS": "1.2", "headerPresenceOnly": true, "maximumResults": 100, "sourceReported": !strings.HasPrefix(source["source"].(string), "uptime:")}}), nil
}
