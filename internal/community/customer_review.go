package community

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type reviewGrant struct {
	Version int    `json:"v"`
	Type    string `json:"type"`
	Device  string `json:"device"`
	Nonce   string `json:"nonce"`
	Issued  int64  `json:"issued"`
	Expires int64  `json:"expires"`
	Claim   string `json:"claim"`
}

func (p *Pilot) issueReview(ctx context.Context, tx pgx.Tx, s *slot, now int64, req request) (response, error) {
	if !s.ongoing() {
		return status(403), nil
	}
	raw := token(32)
	tag, err := tx.Exec(ctx, `UPDATE overline.community_host SET review_hash=$1,review_until=$2,review_at=$3
 WHERE slot AND review_at<$3 AND review_until<=$4`, digest(raw), now+300, req.At, now)
	if err != nil {
		return response{}, err
	}
	if tag.RowsAffected() != 1 {
		return status(409), nil
	}
	return p.issue(reviewGrant{2, "beta-review", s.device, req.Nonce, now, now + 300, raw})
}

func redeemReview(ctx context.Context, tx pgx.Tx, s *slot, now int64, claim string) (response, error) {
	if !s.enabled || !s.ongoing() || s.state != "active" && s.state != "paused" {
		return status(403), nil
	}
	if _, valid := decode(claim, 32); !valid {
		return status(403), nil
	}
	sid, raw := token(16), token(32)
	tag, err := tx.Exec(ctx, `UPDATE overline.community_host SET review_hash=NULL,review_until=0,
 review_session_id=$1,review_session_hash=$2,review_session_until=$3 WHERE slot AND review_hash=$4 AND review_until>$5`,
		sid, digest(raw), now+900, digest(claim), now)
	if err != nil {
		return response{}, err
	}
	if tag.RowsAffected() != 1 {
		return status(403), nil
	}
	s.session, s.reviewOnly = sid, true
	v, err := s.activity(ctx, tx, now)
	return response{200, v, raw}, err
}

// A device can restore its consent screen. The resulting short session has no
// control over existing first-party hosting, schedules or device deletion.
func customerBrowserAction(action string) bool {
	switch action {
	case "status", "logout", "accept-customer-scope", "decline-customer-scope", "withdraw-customer-scope":
		return true
	}
	return false
}
