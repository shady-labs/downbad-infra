package features

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func validSetting(value string) bool {
	switch value {
	case "exposure.private", "exposure.internal", "exposure.public",
		"authentication.none", "authentication.password", "authentication.mfa", "authentication.passkey",
		"permissions.read", "permissions.write", "permissions.admin",
		"encryption.none", "encryption.transport", "encryption.at-rest", "encryption.both",
		"updates.manual", "updates.automatic", "updates.disabled",
		"isolation.shared", "isolation.dedicated",
		"environment-boundaries.separate", "environment-boundaries.connected":
		return true
	}
	return false
}

type baselineTarget struct {
	asset, environment, rule string
	category, observation    string
	revision                 int
}

func (q *request) baselineTarget(actor string) (baselineTarget, error) {
	var t baselineTarget
	switch q.method {
	case "GET":
		p, err := url.ParseQuery(q.r.URL.RawQuery)
		if err != nil || len(p) != 3 || len(p["assetId"]) != 1 || len(p["environment"]) != 1 || len(p["rule"]) != 1 {
			return t, bad("Select one asset, environment and rule.")
		}
		t.asset, t.environment, t.rule = p.Get("assetId"), p.Get("environment"), p.Get("rule")
	case "POST":
		if !strings.HasPrefix(actor, "user:") {
			return t, &Error{403, "Use a workspace member session to approve settings."}
		}
		if q.err != nil {
			return t, q.err
		}
		if q.r.URL.RawQuery != "" || !inventoryFields(q.values, "assetId", "environment", "category", "rule", "observationId", "revision") {
			return t, bad("Approve only the reviewed baseline revision and observation.")
		}
		t.asset, _ = q.values["assetId"].(string)
		t.environment, _ = q.values["environment"].(string)
		t.rule, _ = q.values["rule"].(string)
		t.observation, _ = q.values["observationId"].(string)
		t.category = q.choice("category", q.values["category"], "exposure", "authentication", "permissions", "encryption", "updates", "isolation", "environment-boundaries")
		t.revision = q.integer("revision", nil, 0, 2147483646)
		if q.err != nil {
			return t, q.err
		}
		if !observationUUID(t.observation) {
			return t, bad("An observation ID is required.")
		}
	default:
		return t, missing
	}
	if !observationUUID(t.asset) || !environmentName.MatchString(t.environment) || !environmentName.MatchString(t.rule) {
		return t, bad("Select one asset, environment and rule.")
	}
	return t, nil
}

// Fingerprints compare the approved value directly with the latest one.
// A changed-since-previous flag cannot detect a reversal. Never serialize
// opaque digests, evidence references, writer identity or raw website data.
type baselineReading struct {
	ID          string `json:"observationId"`
	Observed    int64  `json:"observedAt"`
	Version     string `json:"ruleVersion"`
	Outcome     string `json:"outcome"`
	Setting     string `json:"setting,omitempty"`
	Facts       object `json:"facts,omitempty"`
	fingerprint string
}

type baselineApproval struct {
	baselineReading
	Category string `json:"category"`
	Revision int    `json:"revision"`
	Actor    string `json:"acceptedBy"`
	Accepted int64  `json:"acceptedAt"`
}

func (r *baselineReading) normalize(rule string) string {
	facts := r.Facts
	r.Facts = nil
	if validSetting(r.Setting) {
		category, _, _ := strings.Cut(r.Setting, ".")
		return category
	}
	if facts == nil {
		return ""
	}
	// Only project approved, bounded fact names. Website facts are already
	// validated at ingestion. Missing required facts mean unknown coverage.
	var keys []string
	category := "encryption"
	switch rule {
	case "certificate-expiry", "domain-expiry":
		keys = []string{"validUntil"}
		if rule == "domain-expiry" {
			category = "updates"
		}
	case "https-settings":
		keys = []string{"tls"}
	case "response-headers":
		category, keys = "exposure", []string{"hsts", "csp", "noSniff"}
	case "dns-change", "content-change":
		if r.fingerprint == "" {
			return ""
		}
		category = "exposure"
		if rule == "content-change" {
			category, keys = "updates", []string{"excludedSections"}
		}
	default:
		return ""
	}
	r.Facts = object{}
	for _, k := range keys {
		if facts[k] == nil {
			return ""
		}
		r.Facts[k] = facts[k]
	}
	return category
}

func (r baselineReading) differences(old baselineReading, source, rule string) []string {
	changes := []string{}
	if r.Setting != old.Setting {
		changes = append(changes, "setting")
	}
	if r.Version != old.Version {
		changes = append(changes, "ruleVersion")
	}
	// Managed DNS verdicts depend on the approval itself. Accepting a change
	// turns the next identical sample from fail to pass without new drift.
	managedDNS := rule == "dns-change" && strings.HasPrefix(source, "uptime:")
	if !managedDNS && r.Outcome != old.Outcome {
		changes = append(changes, "outcome")
	}
	if r.fingerprint != old.fingerprint {
		changes = append(changes, "fingerprint")
	}
	for _, k := range []string{"validUntil", "tls", "hsts", "csp", "noSniff", "excludedSections"} {
		if r.Facts[k] != old.Facts[k] {
			changes = append(changes, k)
		}
	}
	return changes
}

const readingFields = `o.id,o.observed_at,o.rule_version,o.outcome,coalesce(o.setting,''),w.facts,coalesce(w.fingerprint,'')`
const websiteJoin = ` LEFT JOIN overline.website_observations w ON w.workspace=o.workspace AND w.observation_id=o.id `

func (q *request) baselineHistory(t baselineTarget) ([]baselineApproval, error) {
	rows, err := q.tx.Query(q.ctx, `SELECT b.category,b.revision,b.accepted_by,b.accepted_at,`+readingFields+`
      FROM overline.security_baselines b
      JOIN overline.security_observations o ON o.workspace=b.workspace AND o.id=b.observation_id
        AND o.asset_id=b.asset_id AND o.rule=b.rule`+websiteJoin+`
      WHERE b.workspace=$1 AND b.asset_id=$2 AND b.environment=$3 AND b.rule=$4
      ORDER BY b.revision DESC LIMIT 100`, q.slug, t.asset, t.environment, t.rule)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (baselineApproval, error) {
		var a baselineApproval
		err := row.Scan(&a.Category, &a.Revision, &a.Actor, &a.Accepted, &a.ID, &a.Observed, &a.Version, &a.Outcome, &a.Setting, &a.Facts, &a.fingerprint)
		a.normalize(t.rule)
		return a, err
	})
}

func (q *request) baselines(actor string) (result, error) {
	t, err := q.baselineTarget(actor)
	if err != nil {
		return result{}, err
	}
	// Observations, inventory updates and approvals serialize on one asset.
	// Read the revision and latest observation only after acquiring that lock.
	query := "SELECT checks,source FROM overline.security_assets WHERE workspace=$1 AND id=$2 AND environment=$3"
	approve := q.method == "POST"
	if approve {
		query += " FOR UPDATE"
	}
	var checks []assetCheck
	var source string
	if err := q.row(query, t.asset, t.environment).Scan(&checks, &source); err != nil {
		return result{}, err
	}
	// Hold the observation issuer and key through commit. A source revoked
	// before approval may still be listed in the immutable evidence ledger.
	if approve && !strings.HasPrefix(source, "uptime:") {
		var writer string
		err = q.row(`SELECT k.id FROM overline.security_observations o
            JOIN overline.developer_keys k ON k.workspace=o.workspace AND k.id=o.writer_id
            JOIN overline.app_users u ON u.id=k.issuer
            WHERE o.workspace=$1 AND o.asset_id=$2 AND o.rule=$3 AND o.id=$4
              AND k.revoked IS NULL AND NOT u.suspended FOR SHARE OF k,u`,
			t.asset, t.rule, t.observation).Scan(&writer)
		if errors.Is(err, pgx.ErrNoRows) {
			return result{}, &Error{409, "Review an observation from an active source."}
		}
		if err != nil {
			return result{}, err
		}
	}
	history, err := q.baselineHistory(t)
	if err != nil {
		return result{}, err
	}
	var previous baselineApproval
	if len(history) > 0 {
		previous = history[0]
	}
	now := time.Now().UnixMilli()
	var current baselineReading
	var state string
	err = q.row(`SELECT `+readingFields+`,`+observationState+`
        FROM (SELECT * FROM overline.security_observations WHERE workspace=$1 AND asset_id=$3 AND rule=$4
              ORDER BY `+observationOrder+` LIMIT 1) o`+observationWriter+websiteJoin, now, t.asset, t.rule).
		Scan(&current.ID, &current.Observed, &current.Version, &current.Outcome, &current.Setting, &current.Facts, &current.fingerprint, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		state = "pending"
	} else if err != nil {
		return result{}, err
	}

	idx := slices.IndexFunc(checks, func(c assetCheck) bool { return c.Name == t.rule })
	if idx < 0 && previous.Revision == 0 {
		return result{}, missing
	}
	if idx < 0 || !checks[idx].Enabled || !checks[idx].Supported {
		state = "disabled"
	} else if c := checks[idx]; state == "available" && (now-current.Observed >= int64(c.FreshForSeconds)*1000 || current.Observed > now || c.LastResultAt != nil && *c.LastResultAt > current.Observed) {
		state = "stale"
	}

	category := previous.Category
	diff := []string{}
	var reviewed *baselineReading
	if state == "available" {
		observedCategory := current.normalize(t.rule)
		switch {
		case observedCategory == "" || (previous.Revision > 0 && observedCategory != category):
			state = "incomparable"
		default:
			category = observedCategory
			reviewed = &current
			state = "unapproved"
			if previous.Revision > 0 {
				diff = current.differences(previous.baselineReading, source, t.rule)
				state = "matched"
				if len(diff) > 0 {
					state = "drift"
				}
			}
		}
	}
	if !approve {
		return ok(object{"assetId": t.asset, "environment": t.environment, "rule": t.rule, "asOf": now,
			"category": category, "revision": previous.Revision, "state": state, "current": reviewed,
			"differences": diff, "history": history}), nil
	}
	if (state != "unapproved" && state != "drift") || t.category != category || t.revision != previous.Revision || t.observation != current.ID {
		return result{}, &Error{409, "Review the latest fresh observation and current baseline before accepting this setting."}
	}
	err = q.changed(`INSERT INTO overline.security_baselines
        (workspace,asset_id,environment,rule,category,revision,observation_id,accepted_by,accepted_at)
        SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9 FROM overline.app_members m JOIN overline.app_users u ON u.id=m.user_id
        WHERE m.workspace=$1 AND m.user_id=$10 AND NOT u.suspended FOR SHARE OF m,u`,
		t.asset, t.environment, t.rule, t.category, t.revision+1, current.ID, actor, now, strings.TrimPrefix(actor, "user:"))
	return result{201, object{"revision": t.revision + 1, "observationId": current.ID}}, err
}
