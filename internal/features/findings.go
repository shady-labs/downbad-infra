package features

import (
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/shady-labs/cockblock-api/internal/website"
)

// An exception is effective only until its deadline. Reads don't need a
// scheduler tick or a write to stop treating an expired exception as active.
const findingStatus = `CASE WHEN f.exception_until<=$2 THEN 'open' ELSE f.status END`

const findingSelect = `SELECT f.id,f.asset_id AS "assetId",a.name AS "assetName",a.environment,
    a.source,a.source_id AS "sourceId",f.rule,o.rule_version AS "ruleVersion",
    f.severity,f.guidance,f.owner,f.first_seen AS "firstSeen",f.last_seen AS "lastSeen",
    ` + findingStatus + ` AS status,f.revision,
    CASE WHEN f.exception_until>$2 THEN f.exception_reason END AS "exceptionReason",
    CASE WHEN f.exception_until>$2 THEN f.exception_until END AS "exceptionUntil",
    f.failure_id AS "failureId",o.event_id AS "eventId",o.expires_at AS "evidenceExpiresAt",
    ` + observationState + ` AS "evidenceState",
    CASE WHEN (` + observationState + `)='available' THEN o.evidence_ref::text END AS "evidenceRef",
    f.verified_at AS "verifiedAt",f.verification_id AS "verificationId"
    FROM overline.security_findings f
    JOIN overline.security_assets a ON a.workspace=f.workspace AND a.id=f.asset_id
    JOIN overline.security_observations o ON o.workspace=f.workspace AND o.id=f.failure_id
    ` + observationWriter + ` WHERE f.workspace=$1 `

// Expiry is derived from the original exception. Assignments do not end it,
// while a replacement exception, recovery or manual reopening does.
const findingHistory = `WITH events AS (
    SELECT * FROM overline.security_finding_history WHERE workspace=$1 AND finding_id=$2
)
SELECT revision,action,actor,created,owner,reason,exception_until AS "exceptionUntil",observation_id AS "observationId"
FROM events
UNION ALL
SELECT e.revision,'exceptionExpired','system',e.exception_until,NULL,NULL,NULL,NULL
FROM events e WHERE e.action='excepted' AND e.exception_until<=$3 AND NOT EXISTS (
    SELECT FROM events later WHERE later.revision>e.revision AND later.created<e.exception_until
    AND later.action<>'assigned')
ORDER BY created DESC,revision DESC LIMIT 100`

func (q *request) findings(actor string) (result, error) {
	now := time.Now().UnixMilli()
	if q.method == "GET" && q.path == "/findings" {
		return q.listFindings(now)
	}
	id, matched := strings.CutPrefix(q.path, "/findings/")
	if !matched || !observationUUID(id) {
		return result{}, missing
	}
	switch q.method {
	case "GET":
		f, err := q.one(findingSelect+"AND f.id=$3", now, id)
		if err != nil {
			return result{}, err
		}
		f["history"], err = q.all(findingHistory, id, now)
		return ok(f), err
	case "PATCH":
		if q.err != nil {
			return result{}, q.err
		}
		return q.changeFinding(id, actor)
	}
	return result{}, missing
}

func (q *request) listFindings(now int64) (result, error) {
	params, err := url.ParseQuery(q.r.URL.RawQuery)
	if err != nil || len(params) > 1 || len(params) == 1 && (len(params["after"]) != 1 || !observationUUID(params.Get("after"))) {
		return result{}, bad("Use the previous page's finding ID as the cursor.")
	}
	sql := findingSelect
	args := []any{now}
	if after := params.Get("after"); after != "" {
		var seen int64
		if err := q.row("SELECT last_seen FROM overline.security_findings WHERE workspace=$1 AND id=$2", after).Scan(&seen); err != nil {
			return result{}, err
		}
		sql += "AND (f.last_seen<$3 OR (f.last_seen=$3 AND f.id>$4)) "
		args = append(args, seen, after)
	}
	items, err := q.all(sql+"ORDER BY f.last_seen DESC,f.id LIMIT 101", args...)
	if err != nil {
		return result{}, err
	}
	var next any
	if len(items) > 100 {
		next = items[99]["id"]
		items = items[:100]
	}
	return ok(object{"items": items, "next": next, "asOf": now}), nil
}

type findingChange struct {
	action, owner, reason string
	until                 int64
}

func parseFindingChange(values object, now int64) (findingChange, error) {
	var c findingChange
	c.action, _ = values["action"].(string)
	switch c.action {
	case "assign":
		owner, problem := Text(values["owner"], "owner", 80, false)
		if problem != nil || !website.ValidLabel(owner) || len(values) != 2 {
			return c, bad("Supply one owner label.")
		}
		c.owner = owner
	case "except":
		reason, problem := Text(values["reason"], "reason", 300, false)
		expiry, ok := values["expiresAt"].(float64)
		if problem != nil || strings.IndexFunc(reason, unicode.IsControl) >= 0 || len(values) != 3 || !ok ||
			expiry <= float64(now) || expiry > 253402300799999 || float64(int64(expiry)) != expiry {
			return c, bad("Give a reason and a future expiry in Unix milliseconds.")
		}
		c.reason, c.until = reason, int64(expiry)
	case "acknowledge", "reopen":
		if len(values) != 1 {
			return c, bad("Send only the finding action.")
		}
	default:
		return c, bad("Choose acknowledge, assign, except or reopen.")
	}
	return c, nil
}

func (q *request) changeFinding(id, actor string) (result, error) {
	// A manual reopening can enqueue a new delivery. Serialize with monitor
	// edits before taking the finding lock, as the website worker does.
	if q.values["action"] == "reopen" {
		if err := q.exec(`SELECT FROM overline.monitors m
			JOIN overline.security_findings f ON f.workspace=m.workspace AND f.asset_id=m.website_revision
			WHERE f.workspace=$1 AND f.id=$2 FOR SHARE OF m`, id); err != nil {
			return result{}, err
		}
	}
	var status, owner, reason string
	var until, revision int64
	err := q.row(`SELECT status,owner,coalesce(exception_reason,''),coalesce(exception_until,0),revision
        FROM overline.security_findings WHERE workspace=$1 AND id=$2 FOR UPDATE`, id).Scan(&status, &owner, &reason, &until, &revision)
	if err != nil {
		return result{}, err
	}
	now := time.Now().UnixMilli()
	c, err := parseFindingChange(q.values, now)
	if err != nil {
		return result{}, err
	}
	if status == "excepted" && until <= now {
		status, reason, until = "open", "", 0
	}
	var action string
	switch c.action {
	case "assign":
		if owner != c.owner {
			action, owner = "assigned", c.owner
		}
	case "acknowledge":
		if status == "open" {
			action, status = "acknowledged", "acknowledged"
		} else if status != "acknowledged" {
			return result{}, &Error{409, "Reopen this finding before acknowledging it."}
		}
	case "except":
		if status == "resolved" {
			return result{}, &Error{409, "A resolved finding cannot be excepted."}
		}
		if reason != c.reason || until != c.until {
			action, status, reason, until = "excepted", "excepted", c.reason, c.until
		}
	case "reopen":
		if status != "open" {
			action, status, reason, until = "reopened", "open", "", 0
		}
	}
	if action != "" {
		revision++
		err = q.exec(`UPDATE overline.security_findings SET status=$3,owner=$4,exception_reason=nullif($5,''),
            exception_until=nullif($6::bigint,0),revision=$7,
            reopened_at=CASE WHEN $8='reopened' THEN $9::bigint ELSE reopened_at END,
            verified_at=CASE WHEN $3='resolved' THEN verified_at END,
            verification_id=CASE WHEN $3='resolved' THEN verification_id END
            WHERE workspace=$1 AND id=$2`, id, status, owner, reason, until, revision, action, now)
		if err != nil {
			return result{}, err
		}
		err = q.exec(`INSERT INTO overline.security_finding_history
            (workspace,finding_id,revision,action,actor,created,owner,reason,exception_until)
            VALUES ($1,$2,$3,$4,$5,$6,$7,nullif($8,''),nullif($9::bigint,0))`,
			id, revision, action, actor, now, owner, c.reason, c.until)
		if err != nil {
			return result{}, err
		}
	}
	return ok(object{"id": id, "revision": revision, "status": status}), nil
}
