package emaildelivery

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SignInJob sends one claimed email sign-in, signup or address confirmation link.
type SignInJob struct {
	sender   *Sender
	db       *pgxpool.Pool
	delivery delivery
}

// The emailed proof for one link. Only its digest is stored; a retry derives
// the same value, and rotating the key invalidates outstanding links.
func (s *Sender) signInToken(link string) string {
	mac := hmac.New(sha256.New, []byte(s.key))
	fmt.Fprintf(mac, "downbad-sign-in-v1\x00%s", link)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// ClaimSignInLinks leases queued links. They share the daily budget with
// alerts and invitations under one separate allowance for sign-in email.
func (s *Sender) ClaimSignInLinks(ctx context.Context, db *pgxpool.Pool, now time.Time, limit int) ([]SignInJob, error) {
	if s == nil || limit <= 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var jobs []SignInJob
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		ms := now.UnixMilli()
		_, err := tx.Exec(ctx, `UPDATE overline.email_sign_in_links SET delivery_state='failed',lease=NULL,lease_until=NULL
   WHERE delivery_state='queued' AND (lease_until IS NULL OR lease_until<=$1) AND (expires<=$1 OR attempts>=$2)`, ms, maxAttempts)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id::text,purpose,email,created,expires,attempts FROM overline.email_sign_in_links
   WHERE delivery_state='queued' AND delivery_due<=$1 AND (lease_until IS NULL OR lease_until<=$1)
   ORDER BY delivery_due,id LIMIT $2 FOR UPDATE SKIP LOCKED`, ms, min(5, limit))
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (delivery, error) {
			var d delivery
			err := row.Scan(&d.id, &d.event, &d.address, &d.created, &d.expires, &d.attempts)
			return d, err
		})
		if err != nil {
			return err
		}
		for _, d := range items {
			available, err := reserve(ctx, tx, "sign-in", now, 1)
			if err != nil {
				return err
			}
			if available == 0 {
				if _, err = tx.Exec(ctx, `UPDATE overline.email_sign_in_links SET delivery_state='failed' WHERE id=$1::uuid`, d.id); err != nil {
					return err
				}
				continue
			}
			sum := sha256.Sum256([]byte(s.signInToken(d.id)))
			d.lease = rand.Text()
			d.attempts++
			_, err = tx.Exec(ctx, `UPDATE overline.email_sign_in_links SET token_hash=$2,attempts=$3,lease=$4,lease_until=$5
     WHERE id=$1::uuid`, d.id, hex.EncodeToString(sum[:]), d.attempts, d.lease, now.Add(90*time.Second).UnixMilli())
			if err != nil {
				return err
			}
			jobs = append(jobs, SignInJob{s, db, d})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return jobs, nil
}

// Run rechecks the lease after the claim commits, so a link used or swept in
// between sends nothing.
func (j SignInJob) Run(ctx context.Context, now func() time.Time) error {
	d := j.delivery
	var valid bool
	err := j.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM overline.email_sign_in_links
 WHERE id=$1::uuid AND lease=$2 AND delivery_state='queued' AND lease_until>$3 AND expires>$3 AND email=$4)`,
		d.id, d.lease, now().UnixMilli(), d.address).Scan(&valid)
	if err != nil || !valid {
		return err
	}
	out := j.sender.send(ctx, "pninefive", d)
	state := "failed"
	due := now()
	if out.accepted {
		state = "accepted"
	} else if out.retry && d.attempts < maxAttempts {
		due = due.Add((30 * time.Second) << (d.attempts - 1))
		if due.UnixMilli() < d.expires {
			state = "queued"
		}
	}
	_, err = j.db.Exec(ctx, `UPDATE overline.email_sign_in_links SET delivery_state=$3,delivery_due=$4,lease=NULL,lease_until=NULL
  WHERE id=$1::uuid AND lease=$2 AND delivery_state='queued'`, d.id, d.lease, state, due.UnixMilli())
	return err
}
