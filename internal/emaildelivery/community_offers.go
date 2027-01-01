package emaildelivery

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pendingOfferMail = `SELECT o.id FROM overline.community_customer_offers o
 JOIN overline.app_users u ON u.id=o.user_id AND NOT u.suspended
 JOIN overline.app_emails e ON e.user_id=u.id AND e.email=o.address AND e.verified>0
 JOIN overline.community_customer_project p ON p.slot AND p.revision=o.project_revision AND p.endpoint=o.endpoint
 WHERE o.state='pending' AND o.expires>$1::bigint/1000 AND p.verified_until>$1::bigint/1000
 AND ((o.probe='pilot' AND EXISTS(
  SELECT 1 FROM overline.community_host h JOIN overline.community_gate g USING(slot)
  WHERE h.offer_user_id=o.user_id AND h.device=o.device AND h.guided AND h.stop_at=253402300799
    AND h.state IN ('active','paused') AND h.held_from='' AND g.enabled
 )) OR (o.probe<>'pilot' AND EXISTS(
  SELECT 1 FROM overline.community_contributors c WHERE c.id::text=o.probe AND c.user_id=o.user_id
    AND c.device=o.device AND c.ongoing AND c.state IN ('running','paused')
 )))`

// ClaimCommunityOffer shares the existing community email allowance. An
// accepted or changed offer, revoked pairing or changed address cancels mail.
func (s *Sender) ClaimCommunityOffer(ctx context.Context, db *pgxpool.Pool, now time.Time) (*CommunityReviewJob, error) {
	if s == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var job *CommunityReviewJob
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		ms := now.UnixMilli()
		_, err := tx.Exec(ctx, `UPDATE overline.community_customer_offers SET delivery_state=
 CASE WHEN id IN (`+pendingOfferMail+`) THEN 'failed' ELSE 'cancelled' END,address=NULL,lease=NULL,lease_until=NULL
 WHERE delivery_state='queued' AND (lease_until IS NULL OR lease_until<=$1)
 AND (queued_at<=$2 OR attempts>=$3 OR id NOT IN (`+pendingOfferMail+`))`, ms, now.Add(-maxAge).UnixMilli(), maxAttempts)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM overline.community_customer_offers o
 WHERE expires<$1 AND (state<>'accepted' OR NOT EXISTS(
  SELECT 1 FROM overline.community_customer_project p WHERE p.slot AND p.revision=o.project_revision
 ) OR NOT (
  EXISTS(SELECT 1 FROM overline.community_host h WHERE o.probe='pilot' AND h.offer_user_id=o.user_id AND h.device=o.device)
  OR EXISTS(SELECT 1 FROM overline.community_contributors c WHERE c.id::text=o.probe AND c.user_id=o.user_id AND c.device=o.device)
 ))`, now.Add(-90*24*time.Hour).Unix())
		if err != nil {
			return err
		}
		d := delivery{event: communityOffer}
		err = tx.QueryRow(ctx, `SELECT delivery_id::text,id::text,address,queued_at,attempts FROM overline.community_customer_offers
 WHERE delivery_state='queued' AND due<=$1 AND (lease_until IS NULL OR lease_until<=$1)
 AND id IN (`+pendingOfferMail+`) ORDER BY due,id LIMIT 1 FOR UPDATE SKIP LOCKED`, ms).
			Scan(&d.id, &d.offer, &d.address, &d.created, &d.attempts)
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
			_, err = tx.Exec(ctx, `UPDATE overline.community_customer_offers SET delivery_state='failed',address=NULL,lease=NULL,lease_until=NULL WHERE id=$1::uuid`, d.offer)
			return err
		}
		d.lease = rand.Text()
		d.attempts++
		_, err = tx.Exec(ctx, `UPDATE overline.community_customer_offers SET attempts=$1,lease=$2,lease_until=$3 WHERE id=$4::uuid`,
			d.attempts, d.lease, now.Add(90*time.Second).UnixMilli(), d.offer)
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
