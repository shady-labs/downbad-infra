package community

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	tentativeCapacity = 50
	trialCapacity     = contributorCapacity
	// Admission transactions never hold the contributor job cadence row.
	tentativeGate = 1
	reviewGate    = 2
)

type invitedTrial struct {
	accounts map[string]bool
	until    int64
}

func readInvitedTrial(accounts, until string, now time.Time) invitedTrial {
	expiry, err := time.Parse(time.RFC3339, until)
	if err != nil || !expiry.After(now) || expiry.Sub(now) > 48*time.Hour {
		return invitedTrial{}
	}
	ids := strings.Split(accounts, ",")
	if len(ids) > contributorCapacity {
		return invitedTrial{}
	}
	out := invitedTrial{accounts: make(map[string]bool, len(ids)), until: expiry.Unix()}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		key, err := uuid.Parse(id)
		if err != nil || key == uuid.Nil || key.String() != id || out.accounts[id] {
			return invitedTrial{}
		}
		out.accounts[id] = true
	}
	return out
}

func (p *Pilot) intakeReady() bool { return !p.contributorsDisabled && len(p.key) > 0 }

func (p *Pilot) mayStartPairing(now int64) bool {
	return p.intakeReady() && (p.applicationsOpen || now < p.invited.until)
}

func (p *Pilot) admissionUntil(user string, now int64) int64 {
	if p.intakeReady() {
		if p.applicationsOpen {
			return math.MaxInt64
		}
		if now < p.invited.until && p.invited.accounts[user] {
			return p.invited.until
		}
	}
	return 0
}

func lockAdmission(ctx context.Context, tx pgx.Tx, gate int) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(211,$1)", gate)
	return err
}

const activeReviews = "state <> 'connecting' AND (ongoing OR trial_ends>$1 OR review_state<>'legacy' AND trial_ends>$1-86400)"
const activeTrials = "review_state='trial' AND state<>'connecting' AND trial_ends>$1"

// A browser can fill only the short-lived handshake budget. A worker moves
// an entry into the review queue after proving its key and matching locator.
func applicationCapacityReached(ctx context.Context, tx pgx.Tx, now int64, connecting bool) (bool, error) {
	var full bool
	err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+activeReviews+`) >= $2 OR
 (NOT $3 AND count(*) FILTER (WHERE state='connecting' AND pair_until>$1) >= $4) OR
 count(*) FILTER (WHERE `+activeTrials+`) >= $5
 FROM overline.community_contributors`, now, applicationCapacity, connecting, tentativeCapacity, trialCapacity).Scan(&full)
	return full, err
}

func trialCapacityReached(ctx context.Context, tx pgx.Tx, now int64) (bool, error) {
	var full bool
	err := tx.QueryRow(ctx, `SELECT count(*) >= $2 FROM overline.community_contributors WHERE `+activeTrials,
		now, trialCapacity).Scan(&full)
	return full, err
}

func (p *Pilot) beginApplication(ctx context.Context, tx pgx.Tx, user, locatorValue string, now int64, wantsOngoing bool) error {
	if _, ok := decode(locatorValue, 32); !ok {
		return ErrInput
	}
	until := p.admissionUntil(user, now)
	if until == 0 {
		return ErrApplicationsClosed
	}
	if err := lockAdmission(ctx, tx, tentativeGate); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM overline.community_contributors
 WHERE (state='connecting' AND pair_until<=$1) OR
 (user_id=$2 AND NOT ongoing AND trial_ends<=$1-86400)`, now, user); err != nil {
		return err
	}
	var same bool
	hash := digest(locatorValue)
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.community_contributors
 WHERE user_id=$1 AND locator_hash=$2 AND pair_until>$3)`, user, hash, now).Scan(&same); err != nil || same {
		return err
	}
	if full, err := applicationCapacityReached(ctx, tx, now, false); err != nil {
		return err
	} else if full {
		return ErrApplicationsCapacity
	}
	tag, err := tx.Exec(ctx, `INSERT INTO overline.community_contributors(user_id,locator_hash,state,created,pair_until,trial_ends,want_ongoing)
 SELECT $1,$2,'connecting',$3,$4,$5,$7
 WHERE NOT EXISTS (SELECT 1 FROM overline.community_host WHERE locator=$6)
 AND NOT EXISTS (SELECT 1 FROM overline.community_contributor_declines WHERE user_id=$1 AND expires>$3)
 ON CONFLICT DO NOTHING`, user, hash, now, min(now+pairWindow, until), now+trialWindow-pairWindow, locatorValue, wantsOngoing)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrTransition
	}
	return err
}
