package community

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func (p *Pilot) pairContributor(ctx context.Context, req request) (response, error) {
	now := p.now().Unix()
	if req.At < now-30 || req.At > now+30 {
		return status(409), nil
	}
	if existing, err := pairedContributor(ctx, p.pool.QueryRow, req.Device, now); existing.code != 0 || err != nil {
		return existing, err
	}
	if !p.contributorsDisabled {
		hash := digest(locator(req.Device, req.Nonce))
		var candidate bool
		err := p.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM overline.community_contributors
 WHERE locator_hash=$1 AND state='connecting' AND pair_until>$2)`, hash, now).Scan(&candidate)
		if err != nil {
			return response{}, err
		}
		// Unmatched signed requests never contend for the verified queue lock.
		if candidate {
			return p.bindContributor(ctx, req.Device, hash)
		}
	}
	if p.mayStartPairing(now) {
		return status(204), nil
	}
	return response{}, nil
}

func pairedContributor(ctx context.Context, row func(context.Context, string, ...any) pgx.Row, device string, now int64) (response, error) {
	var active bool
	err := row(ctx, `SELECT (c.ongoing OR c.trial_ends>$2 OR c.review_state<>'legacy' AND c.trial_ends>$2-86400) AND NOT u.suspended
 FROM overline.community_contributors c JOIN overline.app_users u ON u.id=c.user_id WHERE c.device=$1`, device, now).Scan(&active)
	if err == nil {
		if !active {
			return status(410), nil
		}
		return response{200, struct{}{}, ""}, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return response{}, err
}

func (p *Pilot) bindContributor(ctx context.Context, device string, hash []byte) (response, error) {
	out := status(204)
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if err := lockAdmission(ctx, tx, reviewGate); err != nil {
			return err
		}
		now := p.now().Unix()
		if existing, err := pairedContributor(ctx, tx.QueryRow, device, now); existing.code != 0 || err != nil {
			out = existing
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE overline.community_contributors c
 SET device=$2,state='pending',locator_hash=NULL,review_state='trial',trial_started=$1,trial_ends=$5 FROM overline.app_users u
 WHERE c.locator_hash=$3 AND c.state='connecting' AND c.pair_until>$1 AND c.user_id=u.id AND NOT u.suspended
 AND NOT EXISTS (SELECT 1 FROM overline.community_host WHERE device=$2)
 AND (SELECT count(*) FROM overline.community_contributors WHERE `+activeReviews+`) < $4
 AND (SELECT count(*) FROM overline.community_contributors WHERE `+activeTrials+`) < $6`,
			now, device, hash, applicationCapacity, now+trialWindow, trialCapacity)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			out = response{200, struct{}{}, ""}
		}
		return nil
	})
	return out, err
}

func (p *Pilot) serveContributor(ctx context.Context, path string, req request) (response, error) {
	// Even beta-capable workers receive only first-party assignments.
	switch path {
	case "mode", "trial-reopen", "poll", "beta-poll", "result":
	default:
		return status(403), nil
	}
	now := p.now().Unix()
	if req.At < now-30 || req.At > now+30 {
		return status(409), nil
	}
	var id string
	// Unknown worker keys never contend for the shared rate limit lock.
	err := p.pool.QueryRow(ctx, "SELECT id::text FROM overline.community_contributors WHERE device=$1", req.Device).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return status(403), nil
	}
	if err != nil {
		return response{}, err
	}
	var out response
	err = pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		var next int64
		poll := path == "poll" || path == "beta-poll"
		if poll {
			var err error
			next, err = contributorGate(ctx, tx)
			if err != nil {
				return err
			}
		}
		c, err := readContributor(tx.QueryRow(ctx, contributors+" WHERE c.id=$1::uuid AND c.device=$2 FOR UPDATE OF c", id, req.Device))
		now = p.now().Unix()
		if errors.Is(err, pgx.ErrNoRows) || err == nil && c.phase(now) == "expired" {
			out = status(410)
			return nil
		}
		if err != nil {
			return err
		}
		if req.At < now-30 || req.At > now+30 {
			out = status(409)
			return nil
		}
		switch {
		case path == "mode":
			out, err = p.issue(hostingMode{1, "mode", req.Device, req.Nonce, now, c.Ongoing && !p.contributorsDisabled})
			return err
		case path == "trial-reopen":
			if p.contributorsDisabled || c.phase(now) != "trial" && !(c.Ongoing && c.phase(now) == "running") {
				out = status(204)
				return nil
			}
			out, err = p.issue(hostingMode{1, "trial-reopen", req.Device, req.Nonce, now, c.Ongoing})
			return err
		case !c.mayMeasure(now) || p.contributorsDisabled:
			out = status(204)
			if path == "result" {
				out = status(409)
			}
			return nil
		case path == "result":
			out, err = saveContributorResult(ctx, tx, c, req, now)
			return err
		case now < c.next || now < next || req.At <= c.lastPoll || !c.Ongoing &&
			(now+lifetime >= c.TrialEnds || c.trialAttempts >= trialWindow/contributorInterval):
			out = status(204)
			return nil
		default:
			out, err = p.issueContributor(ctx, tx, c, req, now)
			return err
		}
	})
	return out, err
}

func (p *Pilot) issueContributor(ctx context.Context, tx pgx.Tx, c contributor, req request, now int64) (response, error) {
	job := assignment{1, "job", req.Device, token(16), "p95-health", now, now + lifetime, Policy}
	if _, err := tx.Exec(ctx, "UPDATE overline.community_contributor_gate SET next_at=$1 WHERE slot", now+60); err != nil {
		return response{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE overline.community_contributors SET next_at=$1,last_poll=$2,
 trial_attempts=trial_attempts+CASE WHEN review_state='trial' THEN 1 ELSE 0 END WHERE id=$3::uuid`,
		now+contributorInterval, req.At, c.ID); err != nil {
		return response{}, err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO overline.community_contributor_jobs(id,contributor,issued)VALUES($1,$2::uuid,$3)", job.ID, c.ID, now); err != nil {
		return response{}, err
	}
	return p.issue(job)
}

func saveContributorResult(ctx context.Context, tx pgx.Tx, c contributor, req request, now int64) (response, error) {
	tag, err := tx.Exec(ctx, `UPDATE overline.community_contributor_jobs SET measured=$1,status=$2,duration_ms=$3,category=$4
 WHERE id=$5 AND contributor=$6::uuid AND measured IS NULL AND issued<=$7 AND issued+$8>$7 AND issued<=$1+30`,
		req.At, req.Status, req.Total, req.Error, req.ID, c.ID, now, int64(lifetime))
	if err != nil {
		return response{}, err
	}
	if tag.RowsAffected() != 1 {
		return status(409), nil
	}
	if c.reviewState == "trial" && req.Limit > 0 {
		if _, err := tx.Exec(ctx, `UPDATE overline.community_contributors
 SET trial_reserved_kib=GREATEST(trial_reserved_kib,$2) WHERE id=$1::uuid`, c.ID, req.Reserved); err != nil {
			return response{}, err
		}
	}
	return status(204), nil
}
