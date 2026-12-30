package emaildelivery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// InviteJob sends one claimed organization invitation.
type InviteJob struct {
	sender   *Sender
	db       *pgxpool.Pool
	delivery delivery
	org      string
}

// ClaimInvitations leases queued invitation emails. The emailed proof is
// derived here and only its digest is stored, replacing the previous email's.
// Invitations share the daily budget with alerts, with a separate allowance
// per organization.
func (s *Sender) ClaimInvitations(ctx context.Context, db *pgxpool.Pool, now time.Time, limit int) ([]InviteJob, error) {
	if s == nil || limit <= 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var jobs []InviteJob
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		ms := now.UnixMilli()
		_, err := tx.Exec(ctx, `UPDATE overline.organization_invitations SET delivery_state='failed',lease=NULL,lease_until=NULL
   WHERE delivery_state='queued' AND (lease_until IS NULL OR lease_until<=$1)
   AND (state<>'pending' OR expires<=$1 OR sent<=$2 OR attempts>=$3)`, ms, now.Add(-maxAge).UnixMilli(), maxAttempts)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT i.id::text,i.organization,o.name,i.email,i.delivery::text,i.sent,i.expires,i.attempts,i.role,u.name
   FROM overline.organization_invitations i JOIN overline.organizations o ON o.slug=i.organization
   JOIN overline.app_users u ON u.id=i.inviter
   WHERE i.delivery_state='queued' AND i.state='pending' AND i.delivery_due<=$1 AND (i.lease_until IS NULL OR i.lease_until<=$1)
   ORDER BY i.delivery_due,i.id LIMIT $2 FOR UPDATE OF i SKIP LOCKED`, ms, min(3, limit))
		if err != nil {
			return err
		}
		type claimed struct {
			id, orgName string
			d           delivery
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (claimed, error) {
			var c claimed
			err := row.Scan(&c.id, &c.d.invite.organization, &c.orgName, &c.d.address, &c.d.id, &c.d.created, &c.d.invite.expires, &c.d.attempts, &c.d.invite.role, &c.d.invite.inviter)
			c.d.event = "invite"
			return c, err
		})
		if err != nil {
			return err
		}
		for _, c := range items {
			available, err := reserve(ctx, tx, "org:"+c.d.invite.organization, now, 1)
			if err != nil {
				return err
			}
			if available == 0 {
				if _, err = tx.Exec(ctx, `UPDATE overline.organization_invitations SET delivery_state='failed' WHERE id=$1`, c.id); err != nil {
					return err
				}
				continue
			}
			sum := sha256.Sum256([]byte(s.inviteToken(c.d.invite.organization, c.d.id)))
			c.d.lease = rand.Text()
			c.d.attempts++
			_, err = tx.Exec(ctx, `UPDATE overline.organization_invitations SET email_hash=$2,attempts=$3,lease=$4,lease_until=$5
     WHERE id=$1`, c.id, hex.EncodeToString(sum[:]), c.d.attempts, c.d.lease, now.Add(90*time.Second).UnixMilli())
			if err != nil {
				return err
			}
			jobs = append(jobs, InviteJob{s, db, c.d, c.orgName})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return jobs, nil
}

// Run rechecks the lease and the current delivery after the claim commits, so
// a revoke, accept or resend in between sends nothing.
func (j InviteJob) Run(ctx context.Context, now func() time.Time) error {
	d := j.delivery
	var valid bool
	err := j.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM overline.organization_invitations
 WHERE delivery=$1::uuid AND lease=$2 AND delivery_state='queued' AND state='pending' AND lease_until>$3 AND expires>$3 AND email=$4)`,
		d.id, d.lease, now().UnixMilli(), d.address).Scan(&valid)
	if err != nil || !valid {
		return err
	}
	out := j.sender.send(ctx, j.org, d)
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
	_, err = j.db.Exec(ctx, `UPDATE overline.organization_invitations SET delivery_state=$3,delivery_due=$4,lease=NULL,lease_until=NULL
  WHERE delivery=$1::uuid AND lease=$2 AND delivery_state='queued'`, d.id, d.lease, state, due.UnixMilli())
	return err
}
