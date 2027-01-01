package community

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

var ErrTransition = errors.New("pilot transition refused")

// Operator calls are deliberately not routed over HTTP. An invitation can
// only be issued for a pre-agreed public identity and explicit stop time.
func (p *Pilot) Invite(ctx context.Context, device string, stop time.Time) (string, error) {
	if _, ok := decode(device, 32); !ok {
		return "", ErrTransition
	}
	code := token(32)
	_, err := p.locked(ctx, func(tx pgx.Tx, s *slot, now int64) (response, error) {
		if s.enabled || s.device != "" || stop.Unix() <= now+900 || stop.Unix() > now+86400 {
			return response{}, ErrTransition
		}
		if _, err := tx.Exec(ctx, "INSERT INTO overline.community_host(slot,device,state,invite_hash,expires,stop_at)VALUES(true,$1,'invited',$2,$3,$4)", device, digest(code), now+900, stop.Unix()); err != nil {
			return response{}, err
		}
		_, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=true WHERE slot")
		return response{}, err
	})
	if err != nil {
		return "", err
	}
	return code, nil
}
func (p *Pilot) Control(ctx context.Context, action string) error {
	_, err := p.locked(ctx, func(tx pgx.Tx, s *slot, now int64) (response, error) {
		switch action {
		case "delete":
			return response{}, erase(ctx, tx)
		case "quarantine":
			if s.state != "active" && s.state != "paused" {
				return response{}, ErrTransition
			}
			if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET state='quarantined',promotion_pending=false,revision=gen_random_uuid()"); err != nil {
				return response{}, err
			}
		case "stop":
			if _, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=false"); err != nil {
				return response{}, err
			}
			if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET state='revoked',invite_hash=NULL,promotion_pending=false,revision=gen_random_uuid(),revoked_at=CASE WHEN revoked_at=0 THEN $1 ELSE revoked_at END", now); err != nil {
				return response{}, err
			}
		default:
			return response{}, ErrTransition
		}
		return response{}, cancelOpen(ctx, tx)
	})
	return err
}

// Sweep shares the existing worker's maintenance pass. Deadlines are also
// enforced synchronously on every request regardless of scheduler health.
func (p *Pilot) Sweep(ctx context.Context) error {
	now := p.now().Unix()
	contributorsErr := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM overline.community_contributor_jobs WHERE issued<=$1-172800", now); err != nil {
			return err
		}
		return pruneContributors(ctx, tx, now)
	})
	_, err := p.locked(ctx, func(tx pgx.Tx, s *slot, now int64) (response, error) {
		if _, err := tx.Exec(ctx, `WITH expired AS (DELETE FROM overline.community_customer_jobs WHERE issued<=$1-172800)
 DELETE FROM overline.community_customer_audit WHERE at<=$1-7776000`, now); err != nil {
			return response{}, err
		}
		if s.device == "" {
			return response{}, nil
		}
		if now >= s.stop+86400 || s.revokedAt > 0 && now >= s.revokedAt+86400 || s.state == "invited" && now >= s.expires {
			return response{}, erase(ctx, tx)
		}

		if s.ongoing() {
			if _, err := tx.Exec(ctx, `UPDATE overline.community_host SET review_hash=NULL,review_session_hash=NULL,review_session_id='',review_session_until=0
 WHERE slot AND (review_hash IS NULL OR review_until<=$1) AND review_session_until<=$1
 AND (review_hash IS NOT NULL OR review_session_hash IS NOT NULL)`, now); err != nil {
				return response{}, err
			}
			if _, err := tx.Exec(ctx, "SELECT overline.expire_community_jobs()"); err != nil {
				return response{}, err
			}
			if s.session != "" && now >= s.sessionExpires() {
				if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET session_hash=NULL,session_id='' WHERE slot"); err != nil {
					return response{}, err
				}
			}
		}
		if s.enabled && now >= s.stop {
			_, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=false WHERE slot")
			return response{}, err
		}
		return response{}, nil
	})
	return errors.Join(contributorsErr, err)
}
