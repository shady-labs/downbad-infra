package emaildelivery

import (
	"context"
	"crypto/rand"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	communityReview = "community-review"
	communityOffer  = "community-offer"
)

const pendingReview = `SELECT c.revision FROM overline.community_customer_consent c
 JOIN overline.community_customer_project p USING (slot)
 JOIN overline.community_host h ON h.slot=c.slot AND h.device=c.device
 JOIN overline.community_gate g ON g.slot=c.slot
 WHERE c.slot AND c.state='pending' AND p.verified_until>$1::bigint/1000
 AND h.state IN ('active','paused') AND h.held_from='' AND h.stop_at>$1::bigint/1000 AND g.enabled`

// CommunityReviewAddress accepts only a bare, explicitly supplied address.
func CommunityReviewAddress(raw string) bool {
	if raw == "" || len(raw) > 254 || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	addr, err := mail.ParseAddress(raw)
	return err == nil && addr.Name == "" && addr.Address == raw
}

// QueueCommunityReview joins the caller's audited admin transaction. A repeat
// for this revision keeps the original delivery and never changes its address.
func QueueCommunityReview(ctx context.Context, tx pgx.Tx, address string, now time.Time) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO overline.community_review_email(slot,revision,address,state,created,due)
 SELECT true,revision,$2,'queued',$1,$1 FROM (`+pendingReview+`) offer
 ON CONFLICT(slot) DO UPDATE SET revision=excluded.revision,id=excluded.id,address=excluded.address,
 state='queued',created=excluded.created,due=excluded.due,attempts=0,lease=NULL,lease_until=NULL
 WHERE overline.community_review_email.revision<>excluded.revision`, now.UnixMilli(), address)
	return err == nil && tag.RowsAffected() == 1, err
}

type CommunityReviewJob struct {
	sender   *Sender
	db       *pgxpool.Pool
	delivery delivery
}

func (s *Sender) ClaimCommunityReview(ctx context.Context, db *pgxpool.Pool, now time.Time) (*CommunityReviewJob, error) {
	if s == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var job *CommunityReviewJob
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		ms := now.UnixMilli()
		_, err := tx.Exec(ctx, `UPDATE overline.community_review_email SET state=CASE WHEN revision IN (`+pendingReview+`)
 THEN 'failed' ELSE 'cancelled' END,address=NULL,lease=NULL,lease_until=NULL
 WHERE slot AND state='queued' AND (lease_until IS NULL OR lease_until<=$1)
 AND (created<=$2 OR attempts>=$3 OR revision NOT IN (`+pendingReview+`))`, ms, now.Add(-maxAge).UnixMilli(), maxAttempts)
		if err != nil {
			return err
		}
		d := delivery{event: communityReview}
		err = tx.QueryRow(ctx, `SELECT id::text,address,created,attempts FROM overline.community_review_email
 WHERE slot AND state='queued' AND due<=$1 AND (lease_until IS NULL OR lease_until<=$1)
 AND revision IN (`+pendingReview+`) FOR UPDATE SKIP LOCKED`, ms).Scan(&d.id, &d.address, &d.created, &d.attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		available, err := reserve(ctx, tx, communityReview, now, 1)
		if err != nil {
			return err
		}
		if available == 0 {
			_, err = tx.Exec(ctx, `UPDATE overline.community_review_email SET state='failed',address=NULL,lease=NULL,lease_until=NULL WHERE slot`)
			return err
		}
		d.lease = rand.Text()
		d.attempts++
		_, err = tx.Exec(ctx, `UPDATE overline.community_review_email SET attempts=$1,lease=$2,lease_until=$3 WHERE slot`,
			d.attempts, d.lease, now.Add(90*time.Second).UnixMilli())
		if err == nil {
			job = &CommunityReviewJob{s, db, d}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}

func (j CommunityReviewJob) Run(ctx context.Context, now func() time.Time) error {
	d := j.delivery
	validQuery := `SELECT EXISTS (SELECT 1 FROM overline.community_review_email
 WHERE slot AND state='queued' AND id=$2::uuid AND lease=$3 AND lease_until>$1 AND revision IN (` + pendingReview + `))`
	finishQuery := `UPDATE overline.community_review_email SET state=$3,due=$4,
 address=CASE WHEN $3='queued' THEN address END,lease=NULL,lease_until=NULL
 WHERE slot AND id=$1::uuid AND lease=$2 AND state='queued'`
	if d.event == communityOffer {
		validQuery = `SELECT EXISTS (SELECT 1 FROM overline.community_customer_offers
 WHERE delivery_id=$2::uuid AND delivery_state='queued' AND lease=$3 AND lease_until>$1 AND id IN (` + pendingOfferMail + `))`
		finishQuery = `UPDATE overline.community_customer_offers SET delivery_state=$3,due=$4,
 address=CASE WHEN $3='queued' THEN address END,lease=NULL,lease_until=NULL
 WHERE delivery_id=$1::uuid AND lease=$2 AND delivery_state='queued'`
	}
	var valid bool
	err := j.db.QueryRow(ctx, validQuery, now().UnixMilli(), d.id, d.lease).Scan(&valid)
	if err != nil || !valid {
		return err
	}
	out := j.sender.send(ctx, "New Delhi pilot", d)
	state := "failed"
	due := now()
	if out.accepted {
		state = "accepted"
	} else if out.retry && d.attempts < maxAttempts {
		due = due.Add((30 * time.Second) << (d.attempts - 1))
		if due.Before(time.UnixMilli(d.created).Add(maxAge)) {
			state = "queued"
		}
	}
	_, err = j.db.Exec(ctx, finishQuery, d.id, d.lease, state, due.UnixMilli())
	return err
}
