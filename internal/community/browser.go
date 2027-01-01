package community

import (
	"context"
	"crypto/subtle"
	"github.com/jackc/pgx/v5"
	"net/http"
)

type consent struct {
	Review           string `json:"review"`
	CustomerRevision string `json:"customerRevision"`
	Locator          string `json:"locator"`
	Invite           string `json:"invite"`
	Device           string `json:"device"`
	Policy           string `json:"policy"`
	Consent          bool   `json:"consent"`
	Session          string `json:"session"`
	Start            *int   `json:"start"`
	End              *int   `json:"end"`
}
type reading struct {
	At     int64  `json:"at"`
	Status int    `json:"status"`
	First  int    `json:"firstMs"`
	Total  int    `json:"totalMs"`
	Error  string `json:"error"`
}
type view struct {
	CustomerScope      *customerScope `json:"customerScope,omitempty"`
	CustomerReviewOnly bool           `json:"customerReviewOnly,omitempty"`
	Ongoing            bool           `json:"ongoing"`
	PromotionPending   bool           `json:"promotionPending"`
	Guided             bool           `json:"guided"`
	Accepted           int            `json:"accepted"`
	Reserved           int            `json:"reservedKiB,omitempty"`
	Limit              int            `json:"limitMiB,omitempty"`
	State              string         `json:"state"`
	Session            string         `json:"session"`
	Start              int            `json:"start"`
	End                int            `json:"end"`
	Expires            int64          `json:"expires"`
	Stop               int64          `json:"stop"`
	LastSuccess        int64          `json:"lastSuccess"`
	LastAttempt        int64          `json:"lastAttempt"`
	Next               int64          `json:"next"`
	Recent             []reading      `json:"recent"`
}

func endSession(state string) response {
	return response{200, view{State: state, Recent: []reading{}}, "-"}
}

func (p *Pilot) browser(ctx context.Context, r *http.Request, action string, data []byte) (response, error) {
	var req consent
	if !strict(data, &req) {
		return status(400), nil
	}
	cookies := r.CookiesNamed(cookie)
	reviews := r.CookiesNamed(reviewCookie)
	reviewOnly := action != "redeem" && action != "redeem-review" && len(reviews) == 1
	if len(reviews) > 1 {
		return status(400), nil
	}
	if reviewOnly {
		cookies = reviews
	}
	if action == "redeem" {
		if _, ok := decode(req.Invite, 32); !ok {
			return status(403), nil
		}
	} else if action != "redeem-review" && len(cookies) != 1 {
		if action != "status" || len(cookies) > 1 {
			return status(401), nil
		}
		if len(p.key) == 0 {
			return status(404), nil
		}
		var enabled bool
		err := p.pool.QueryRow(ctx, "SELECT enabled FROM overline.community_gate WHERE slot").Scan(&enabled)
		if !enabled {
			return status(404), err
		}
		return status(401), err
	}
	return p.locked(ctx, func(tx pgx.Tx, s *slot, now int64) (response, error) {
		if action == "redeem-review" {
			if len(p.key) == 0 || len(cookies) > 1 {
				return status(403), nil
			}
			return redeemReview(ctx, tx, s, now, req.Review)
		}
		if action == "redeem" {
			if !s.enabled || len(p.key) == 0 {
				return status(404), nil
			}
			if s.state != "invited" || now >= s.expires || now >= s.stop {
				return status(403), nil
			}
			sid, raw := token(16), token(32)
			tag, err := tx.Exec(ctx, "UPDATE overline.community_host SET invite_hash=NULL,session_hash=$1,session_id=$2 WHERE invite_hash=$3", digest(raw), sid, digest(req.Invite))
			if err != nil || tag.RowsAffected() != 1 {
				return status(403), err
			}
			s.session = sid
			return response{200, s.info(now), raw}, nil
		}
		expires := s.sessionExpires()
		hashField := "session_hash"
		if reviewOnly {
			s.session, s.reviewOnly, expires = s.reviewSession, true, s.reviewSessionUntil
			hashField = "review_session_hash"
		}
		if s.session == "" || now >= expires {
			return status(401), nil
		}
		var valid bool
		if err := tx.QueryRow(ctx, "SELECT "+hashField+"=$1 FROM overline.community_host WHERE slot", digest(cookies[0].Value)).Scan(&valid); err != nil {
			return response{}, err
		}
		if !valid {
			return status(401), nil
		}
		if action != "status" && subtle.ConstantTimeCompare([]byte(req.Session), []byte(s.session)) != 1 {
			return status(403), nil
		}
		if reviewOnly && !customerBrowserAction(action) {
			return status(403), nil
		}
		if action == "logout" {
			if reviewOnly {
				_, err := tx.Exec(ctx, "UPDATE overline.community_host SET review_session_hash=NULL,review_session_id='',review_session_until=0 WHERE slot")
				return response{200, view{State: "signed_out", Recent: []reading{}, CustomerReviewOnly: true}, "-"}, err
			}
			_, err := tx.Exec(ctx, "UPDATE overline.community_host SET session_hash=NULL,session_id='',locator='',pair_until=0,promotion_pending=false,revision=gen_random_uuid() WHERE slot")
			return endSession("signed_out"), err
		}
		if action == "delete" || action == "deny" && s.state == "invited" {
			if err := erase(ctx, tx); err != nil {
				return response{}, err
			}
			if action == "deny" {
				return endSession("denied"), nil
			}
			return endSession("deleted"), nil
		}
		if s.state == "invited" && now >= s.expires {
			return status(403), nil
		}
		if len(p.key) == 0 && action != "revoke" {
			return status(503), nil
		}
		if !s.enabled || now >= s.stop {
			s.state = "revoked"
		}
		if s.heldFrom != "" && (action == "pause" || action == "resume") {
			return status(409), nil
		}
		if action != "status" {
			switch action {
			case "accept":
				if !s.guided || s.state != "invited" || s.policy != "" || !req.Consent || req.Policy != s.acceptedPolicy() || now+lifetime >= s.stop {
					return status(403), nil
				}
				s.policy = s.acceptedPolicy()
				if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET approved_at=$1,policy=$2,ongoing_at=CASE WHEN $3 THEN $1::bigint ELSE 0 END WHERE slot", now, s.policy, s.ongoing()); err != nil {
					return response{}, err
				}
			case "connect":
				if _, ok := decode(req.Locator, 32); !ok || !s.guided || s.state != "invited" || s.policy != s.acceptedPolicy() || now+lifetime >= s.stop {
					return status(403), nil
				}
				s.locator = req.Locator
				s.pairUntil = min(now+300, s.expires)
				if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET locator=$1,pair_until=$2 WHERE slot", s.locator, s.pairUntil); err != nil {
					return response{}, err
				}
			case "approve":
				if s.guided || s.state != "invited" || req.Device != s.device || !req.Consent || req.Policy != Policy || now+lifetime >= s.stop {
					return status(403), nil
				}
				s.state = "active"
				if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET approved_at=$1,policy=$2 WHERE slot", now, Policy); err != nil {
					return response{}, err
				}
			case "promote", "decline-promotion":
				if !s.guided || !s.promotionPending || s.policy != Policy || s.ongoing() || s.state != "active" && s.state != "paused" {
					return status(409), nil
				}
				if action == "promote" {
					if !req.Consent || req.Policy != ongoingPolicy {
						return status(403), nil
					}
					s.policy, s.stop = ongoingPolicy, ongoingStop
					if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET promotion_pending=false,policy=$1,stop_at=$2,ongoing_at=$3,revision=gen_random_uuid() WHERE slot", s.policy, s.stop, now); err != nil {
						return response{}, err
					}
				} else {
					if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET promotion_pending=false,revision=gen_random_uuid() WHERE slot"); err != nil {
						return response{}, err
					}
				}
				s.promotionPending = false
				// A grant extension cannot reset a pause, issue work or cancel an outstanding check.
				v, err := s.activity(ctx, tx, now)
				return response{200, v, ""}, err
			case "accept-customer-scope", "decline-customer-scope", "withdraw-customer-scope":
				ok, err := s.updateCustomerConsent(ctx, tx, now, action, req)
				if err != nil {
					return response{}, err
				}
				if !ok {
					return status(409), nil
				}
				v, err := s.activity(ctx, tx, now)
				return response{200, v, ""}, err
			case "pause":
				if s.state != "active" {
					return status(409), nil
				}
				s.state = "paused"
			case "resume":
				if s.state != "paused" {
					return status(409), nil
				}
				s.state = "active"
			case "schedule":
				if s.state != "active" && s.state != "paused" {
					return status(409), nil
				}
				if req.Start == nil || req.End == nil || *req.Start < 0 || *req.End > 24 || *req.Start >= *req.End {
					return status(400), nil
				}
				s.start, s.end = *req.Start, *req.End
			case "revoke":
				s.state = "revoked"
				s.promotionPending = false
				if s.revokedAt == 0 {
					s.revokedAt = now
				}
				if _, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=false WHERE slot"); err != nil {
					return response{}, err
				}
			default:
				return status(404), nil
			}
			if err := cancelOpen(ctx, tx); err != nil {
				return response{}, err
			}
			if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET state=$1,start_hour=$2,end_hour=$3,revoked_at=$4,promotion_pending=$5,revision=gen_random_uuid() WHERE slot", s.state, s.start, s.end, s.revokedAt, s.promotionPending); err != nil {
				return response{}, err
			}
		}
		v, err := s.activity(ctx, tx, now)
		return response{200, v, ""}, err
	})
}
func (s *slot) activity(ctx context.Context, tx pgx.Tx, now int64) (view, error) {
	v := s.info(now)
	v.CustomerReviewOnly = s.reviewOnly
	var err error
	if s.ongoing() {
		v.CustomerScope, err = readCustomerScope(ctx, tx, s.device)
		if err != nil {
			return v, err
		}
	}
	rows, err := tx.Query(ctx, "SELECT measured,status,first_ms,total_ms,category FROM overline.community_jobs WHERE measured IS NOT NULL ORDER BY issued DESC")
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var d reading
		if err = rows.Scan(&d.At, &d.Status, &d.First, &d.Total, &d.Error); err != nil {
			return v, err
		}
		v.Accepted++
		if len(v.Recent) < 6 {
			v.Recent = append(v.Recent, d)
		}
		if v.LastAttempt == 0 {
			v.LastAttempt = d.At
		}
		if d.Status == 200 && v.LastSuccess == 0 {
			v.LastSuccess = d.At
		}
	}
	if s.state == "active" {
		v.State = "waiting"
		if v.LastAttempt > 0 {
			v.State = "fresh"
			if now-v.LastAttempt > 600 {
				v.State = "stale"
			}
		} else if s.next > 0 && s.next <= now && s.lastPoll > 0 {
			v.State = "stale"
		}
	}
	if s.heldFrom != "" && s.state == "paused" {
		v.State = "held"
	}
	return v, rows.Err()
}
func (s *slot) info(now int64) view {
	v := view{Guided: s.guided, Ongoing: s.ongoing(), PromotionPending: s.promotionPending && s.enabled && now < s.stop && (s.state == "active" || s.state == "paused"), Reserved: s.reserved, Limit: s.limit, State: s.state, Start: s.start, End: s.end, Session: s.session, Expires: s.visibleStop(), Stop: s.visibleStop(), Next: s.due(now), Recent: []reading{}}
	if s.state == "invited" {
		v.Expires = s.expires
		if s.guided && s.policy == s.acceptedPolicy() {
			v.State = "setup"
			if s.locator != "" && now < s.pairUntil {
				v.State = "pairing"
			}
		}
	}
	return v
}
func erase(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=false WHERE slot"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "DELETE FROM overline.community_host WHERE slot")
	return err
}
