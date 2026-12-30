package features

import (
	"errors"
	"time"

	guuid "github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Only normalized metadata participates in replay equality. The trusted key,
// workspace, receipt time and internal ID never come from a submitted event.
type observation struct {
	Version                                      int
	AssetID, EventID, Rule, RuleVersion, Outcome string
	ObservedAt                                   int64
	GapReason, EvidenceRef, Setting              string
	ExpiresAt                                    int64
}

func observationUUID(s string) bool {
	u, err := guuid.Parse(s)
	return err == nil && u != guuid.Nil && u.String() == s
}

func parseObservation(values object, now int64) (observation, error) {
	var e observation
	if !inventoryFields(values, "version", "assetId", "eventId", "rule", "ruleVersion", "observedAt", "outcome", "gapReason", "evidenceRef", "expiresAt", "setting") {
		return e, bad("Send only observation metadata.")
	}
	v := input{values: values}
	e.Version = v.integer("version", nil, 1, 1)
	e.AssetID = v.text("assetId", 36, nil)
	e.EventID = v.text("eventId", 64, nil)
	e.Rule = v.text("rule", 64, nil)
	e.RuleVersion = v.text("ruleVersion", 64, nil)
	e.Outcome = v.choice("outcome", values["outcome"], "pass", "fail", "gap")
	observed := inventoryTime(&v, "observedAt", now)
	if v.err != nil {
		return e, v.err
	}
	if observed == nil || !observationUUID(e.AssetID) || !environmentName.MatchString(e.EventID) || !environmentName.MatchString(e.Rule) || !environmentName.MatchString(e.RuleVersion) {
		return e, bad("Supply the asset UUID, event ID, rule, rule version and source timestamp.")
	}
	e.ObservedAt = *observed
	if raw, present := values["setting"]; present {
		e.Setting, _ = raw.(string)
		if e.Outcome == "gap" || !validSetting(e.Setting) {
			return e, bad("Supply a supported setting only for a check result.")
		}
	}
	if e.Outcome == "gap" {
		_, ref := values["evidenceRef"]
		_, expiry := values["expiresAt"]
		if ref || expiry {
			return e, bad("A collection gap cannot include evidence.")
		}
		e.GapReason = v.choice("gapReason", values["gapReason"], "timeout", "unavailable", "disconnected")
	} else {
		if _, gap := values["gapReason"]; gap {
			return e, bad("A check result requires an evidence reference and expiry.")
		}
		e.EvidenceRef = v.text("evidenceRef", 36, nil)
		expiry, ok := values["expiresAt"].(float64)
		if !observationUUID(e.EvidenceRef) || !ok || expiry <= float64(e.ObservedAt) || expiry > float64(e.ObservedAt+30*86400000) || float64(int64(expiry)) != expiry {
			return e, bad("Use an evidence UUID and an expiry within 30 days of observation.")
		}
		e.ExpiresAt = int64(expiry)
	}
	return e, v.err
}

func (q *request) observations(keyID string) (result, error) {
	if q.path != "/v1/observations" || (q.method != "GET" && q.method != "POST") {
		return result{}, missing
	}
	now := time.Now().UnixMilli()
	if q.method == "GET" {
		params := q.r.URL.Query()
		asset := params.Get("assetId")
		if len(params) != 1 || len(params["assetId"]) != 1 || !observationUUID(asset) {
			return result{}, bad("Choose one inventory asset.")
		}
		return q.observationHistory(asset, now)
	}
	if q.err != nil {
		return result{}, q.err
	}
	e, err := parseObservation(q.values, now)
	if err != nil {
		return result{}, err
	}

	// Lock the binding and asset through commit. Concurrent retries must see
	// the first insert, including retries from a replacement credential.
	var checks []assetCheck
	err = q.row(`SELECT a.checks FROM overline.security_assets a
      JOIN overline.developer_keys k ON k.workspace=a.workspace AND k.observation_asset_id=a.id
      JOIN overline.app_users u ON u.id=k.issuer
      WHERE a.workspace=$1 AND a.id=$2 AND a.source NOT LIKE 'uptime:%' AND k.id=$3 AND k.revoked IS NULL AND k.expires>$4 AND NOT u.suspended
      FOR UPDATE OF a FOR SHARE OF k,u`, e.AssetID, keyID, now).Scan(&checks)
	if errors.Is(err, pgx.ErrNoRows) {
		return result{}, &Error{403, "Source is not authorized for this asset."}
	}
	if err != nil {
		return result{}, err
	}

	var id string
	var prior observation
	var received int64
	err = q.row(`SELECT id,received_at,version,asset_id,event_id,rule,rule_version,observed_at,outcome,
        coalesce(gap_reason,''),coalesce(evidence_ref::text,''),coalesce(expires_at,0),coalesce(setting,'')
        FROM overline.security_observations WHERE workspace=$1 AND asset_id=$2 AND event_id=$3`, e.AssetID, e.EventID).
		Scan(&id, &received, &prior.Version, &prior.AssetID, &prior.EventID, &prior.Rule, &prior.RuleVersion,
			&prior.ObservedAt, &prior.Outcome, &prior.GapReason, &prior.EvidenceRef, &prior.ExpiresAt, &prior.Setting)
	if err == nil {
		if prior != e {
			return result{}, &Error{409, "The event ID already identifies another observation."}
		}
		return ok(object{"id": id, "receivedAt": received, "replayed": true}), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return result{}, err
	}
	for _, c := range checks {
		if c.Name != e.Rule || !c.Supported || !c.Enabled {
			continue
		}
		id = uuid()
		err = q.exec(`INSERT INTO overline.security_observations
            (workspace,id,asset_id,writer_id,version,event_id,rule,rule_version,observed_at,received_at,outcome,gap_reason,evidence_ref,expires_at,setting)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12,''),nullif($13,'')::uuid,nullif($14::bigint,0),nullif($15,''))`,
			id, e.AssetID, keyID, e.Version, e.EventID, e.Rule, e.RuleVersion, e.ObservedAt, now, e.Outcome, e.GapReason, e.EvidenceRef, e.ExpiresAt, e.Setting)
		if err != nil {
			return result{}, err
		}
		return result{201, object{"id": id, "receivedAt": now, "replayed": false}}, nil
	}
	return result{}, &Error{409, "Choose a supported, enabled check for this asset."}
}

// Read-time state is shared by history and coverage. Never reactivate old
// evidence just because a disconnected source has been issued a new key.
const observationState = `CASE WHEN o.outcome='gap' THEN 'gap'
    WHEN o.writer_id='uptime' THEN CASE
      WHEN NOT EXISTS (SELECT FROM overline.monitors sm WHERE sm.workspace=o.workspace
          AND sm.website_revision=o.asset_id AND sm.website_enabled AND NOT sm.paused) THEN 'disconnected'
      WHEN o.expires_at<=$2 THEN 'expired' ELSE 'available' END
    WHEN k.id IS NULL OR k.revoked IS NOT NULL OR k.expires<= $2 OR u.suspended THEN 'disconnected'
    WHEN o.expires_at<= $2 THEN 'expired' ELSE 'available' END`

const observationWriter = ` LEFT JOIN overline.developer_keys k ON k.workspace=o.workspace AND k.id=o.writer_id
    LEFT JOIN overline.app_users u ON u.id=k.issuer `

// Source time orders history. At equal times prefer a gap, then failure,
// over a pass. The event ID is the final stable tie breaker.
const observationOrder = `observed_at DESC,(outcome='gap') DESC,outcome,event_id DESC`

// Resolve one observation per configured check with indexed lookups, even
// when the ledger is much larger than the inventory. This runs in the same
// repeatable-read snapshot as the inventory, without exposing evidence.
func (q *request) applyObservations(items []inventoryAsset, now int64) error {
	type target struct {
		asset *inventoryAsset
		check *assetCheck
	}
	type key struct{ asset, rule string }
	checks := map[key]target{}
	for i := range items {
		a := &items[i]
		for j := range a.Checks {
			c := &a.Checks[j]
			checks[key{a.ID, c.Name}] = target{a, c}
		}
	}
	if len(checks) == 0 {
		return nil
	}
	rows, err := q.tx.Query(q.ctx, `SELECT a.id,o.rule,o.observed_at,`+observationState+`
        FROM overline.security_assets a
        CROSS JOIN LATERAL jsonb_array_elements(a.checks) c
        CROSS JOIN LATERAL (SELECT * FROM overline.security_observations
            WHERE workspace=$1 AND asset_id=a.id AND rule=c->>'name'
            ORDER BY `+observationOrder+` LIMIT 1) o`+observationWriter+` WHERE a.workspace=$1`, q.slug, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k key
		var at int64
		var state string
		if err := rows.Scan(&k.asset, &k.rule, &at, &state); err != nil {
			return err
		}
		t, ok := checks[k]
		if !ok {
			continue
		}
		if t.asset.LastObservedAt == nil || *t.asset.LastObservedAt < at {
			t.asset.LastObservedAt = &at
		}
		if t.check.LastResultAt != nil && *t.check.LastResultAt > at {
			continue
		}
		switch state {
		case "gap", "disconnected":
			t.check.LastResultAt = nil
		case "expired":
			t.check.expired = true
			t.check.LastResultAt = &at
		default:
			t.check.LastResultAt = &at
		}
	}
	return rows.Err()
}

func (q *request) observationHistory(asset string, now int64) (result, error) {
	source, err := q.one(`SELECT id,source,source_id AS "sourceId",environment FROM overline.security_assets WHERE workspace=$1 AND id=$2`, asset)
	if err != nil {
		return result{}, err
	}
	items, err := q.all(`SELECT id,asset_id AS "assetId",version,event_id AS "eventId",rule,rule_version AS "ruleVersion",
        observed_at AS "observedAt",received_at AS "receivedAt",outcome,gap_reason AS "gapReason",
        CASE WHEN state='available' THEN evidence_ref::text END AS "evidenceRef",CASE WHEN state='available' THEN setting END AS setting,expires_at AS "expiresAt",state
        FROM (SELECT o.*,`+observationState+` AS state FROM overline.security_observations o`+observationWriter+`
        WHERE o.workspace=$1 AND o.asset_id=$3) history ORDER BY `+observationOrder+` LIMIT 100`, now, asset)
	if err != nil {
		return result{}, err
	}
	return ok(object{"asset": source, "items": items, "asOf": now}), nil
}
