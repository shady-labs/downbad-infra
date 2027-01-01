package community

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/emaildelivery"
)

// Only the authenticated platform-admin handler calls Admin, inside the same
// transaction as the audit insert. Browser sessions and worker keys never get
// access to this path.
type adminCommand struct {
	SkipTrial bool   `json:"skipTrial"`
	Action    string `json:"action"`
	Revision  string `json:"revision"`
	Stop      int64  `json:"stop"`
	Confirmed bool   `json:"confirmed"`
	Workspace string `json:"workspace,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
	Recipient string `json:"recipient,omitempty"`
}

var ErrInput = errors.New("invalid pilot command")
var ErrReviewEmailUnavailable = errors.New("host review email unavailable")

func (s slot) phase(now int64) string {
	switch {
	case s.state == "":
		return "empty"
	case !s.enabled || s.state == "revoked":
		return "revoked"
	case now >= s.stop || s.state == "invited" && now >= s.expires:
		return "expired"
	case s.heldFrom != "" && s.state == "paused":
		return "held"
	default:
		return s.state
	}
}

func (s slot) canPromote(now int64, ready bool) bool {
	phase := s.phase(now)
	return ready && s.guided && !s.ongoing() && !s.promotionPending &&
		(phase == "active" || phase == "paused" || phase == "held") && s.session != "" && now < s.sessionExpires()
}
func (s slot) version() string {
	if s.revision == "" {
		return "empty"
	}
	return s.revision
}

// A new link has no pre-bound credential. The placeholder is never a valid
// device key, including on rollback to an older binary.
func (s slot) change(ctx context.Context, tx pgx.Tx, now int64, c adminCommand, ready bool) (string, error) {
	if c.Revision != s.version() {
		return "", ErrTransition
	}
	phase := s.phase(now)
	live := phase == "active" || phase == "paused"
	if c.Action != "invite" && (c.Confirmed && c.Action != "promote" || c.Stop != 0 || c.SkipTrial) {
		return "", ErrInput
	}
	switch c.Action {
	case "invite":
		if !ready || phase != "empty" || s.enabled {
			return "", ErrTransition
		}
		if !c.Confirmed || c.SkipTrial && c.Stop != 0 || c.Stop != 0 && (c.Stop <= now+inviteTTL || c.Stop > now+86400) {
			return "", ErrInput
		}
		if c.SkipTrial {
			c.Stop = ongoingStop
		} else if c.Stop == 0 {
			c.Stop = now + 86400
		}
		code := token(32)
		if _, err := tx.Exec(ctx, "INSERT INTO overline.community_host(slot,device,state,invite_hash,expires,stop_at,guided) VALUES(true,'unbound','invited',$1,$2,$3,true)", digest(code), now+inviteTTL, c.Stop); err != nil {
			return "", err
		}
		_, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=true WHERE slot")
		return code, err
	case "promote":
		if !c.Confirmed {
			return "", ErrInput
		}
		if !s.canPromote(now, ready) {
			return "", ErrTransition
		}
		// An offer alone leaves the grant, outstanding jobs and deadline intact.
		_, err := tx.Exec(ctx, "UPDATE overline.community_host SET promotion_pending=true,revision=gen_random_uuid() WHERE slot")
		return "", err
	case "pause":
		if !live {
			return "", ErrTransition
		}
		s.heldFrom, s.state = s.state, "paused"
	case "resume":
		if phase != "held" || !ready {
			return "", ErrTransition
		}
		s.state, s.heldFrom = s.heldFrom, ""
	case "quarantine":
		if !live && phase != "held" {
			return "", ErrTransition
		}
		s.state, s.heldFrom = "quarantined", ""
	case "revoke":
		if phase == "empty" || phase == "revoked" {
			return "", ErrTransition
		}
		s.state, s.heldFrom = "revoked", ""
		s.revokedAt = now
		if _, err := tx.Exec(ctx, "UPDATE overline.community_gate SET enabled=false WHERE slot"); err != nil {
			return "", err
		}
	case "delete":
		if phase != "revoked" && phase != "expired" {
			return "", ErrTransition
		}
		return "", erase(ctx, tx)
	default:
		return "", ErrInput
	}
	if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET state=$1,held_from=$2,revoked_at=$3,promotion_pending=promotion_pending AND $1 IN ('active','paused'),revision=gen_random_uuid(),invite_hash=NULL,locator='',pair_until=0 WHERE slot", s.state, s.heldFrom, s.revokedAt); err != nil {
		return "", err
	}
	return "", cancelOpen(ctx, tx)
}

func (p *Pilot) Admin(ctx context.Context, tx pgx.Tx, raw []byte) (map[string]any, string, error) {
	var c adminCommand
	if raw != nil && (!strict(raw, &c) || c.Action == "") {
		return nil, "", ErrInput
	}
	if raw != nil && c.Action == "admit-customer-project" {
		if !c.Confirmed {
			return nil, "", ErrInput
		}
		if err := p.verifyCustomerProject(ctx, c.Workspace, c.Endpoint); err != nil {
			return nil, "", err
		}
	}
	if !customerAdminAction(c.Action) && (c.Workspace != "" || c.Endpoint != "") {
		return nil, "", ErrInput
	}
	mailReady := emaildelivery.Configured()
	switch c.Action {
	case "offer-customer-scope", "email-customer-scope":
		if c.Recipient != "" || c.Action == "email-customer-scope" {
			if !emaildelivery.CommunityReviewAddress(c.Recipient) {
				return nil, "", ErrInput
			}
			if !mailReady {
				return nil, "", ErrReviewEmailUnavailable
			}
		}
	default:
		if c.Recipient != "" {
			return nil, "", ErrInput
		}
	}
	s, err := lockSlot(ctx, tx)
	if err != nil {
		return nil, "", err
	}
	now := p.now().Unix()
	ready := len(p.key) > 0
	var code string
	if raw != nil {
		if customerAdminAction(c.Action) {
			err = s.changeCustomer(ctx, tx, now, c, ready)
		} else {
			code, err = s.change(ctx, tx, now, c, ready)
		}
		if err != nil {
			return nil, "", err
		}
		s, err = lockSlot(ctx, tx)
		if err != nil {
			return nil, "", err
		}
	}
	v, err := s.activity(ctx, tx, now)
	if err != nil {
		return nil, "", err
	}
	phase := s.phase(now)
	if v.State == "invited" && s.redeemed {
		v.State = "review"
	}
	if phase != "active" && phase != "invited" {
		v.State = phase
		v.Next = 0
	}
	var issued, failed int
	if err := tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER (WHERE status<>200) FROM overline.community_jobs").Scan(&issued, &failed); err != nil {
		return nil, "", err
	}
	result := map[string]any{
		"state": v.State, "revision": s.version(), "ready": ready, "expires": v.Expires, "stop": v.Stop,
		"ongoing": v.Ongoing, "guided": v.Guided, "promotionPending": v.PromotionPending,
		"canPromote": s.canPromote(now, ready), "start": v.Start, "end": v.End,
		"lastAttempt": v.LastAttempt, "lastSuccess": v.LastSuccess, "next": v.Next,
		"accepted": v.Accepted, "issued": issued, "failed": failed, "recent": v.Recent,
	}
	project, err := readCustomerProject(ctx, tx, false)
	if err != nil {
		return nil, "", err
	}
	result["customerControls"], result["customerDispatchOpen"] = true, CustomerDispatchEnabled()
	result["customerReviewEmailReady"] = mailReady
	if project != nil {
		result["customerProject"] = project
	}
	if v.CustomerScope != nil {
		result["customerScope"] = v.CustomerScope
		var state string
		err := tx.QueryRow(ctx, "SELECT state FROM overline.community_review_email WHERE slot AND revision=$1::uuid", v.CustomerScope.Revision).Scan(&state)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, "", err
		}
		if err == nil {
			result["customerReviewEmail"] = state
		}
	}
	if code != "" {
		result["invite"] = code
	}
	if c.SkipTrial {
		return result, "invite ongoing", nil
	}
	return result, c.Action, nil
}
