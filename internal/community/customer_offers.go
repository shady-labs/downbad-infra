package community

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/emaildelivery"
)

const (
	customerOfferLifetime = 48 * 3600
	customerOfferResendMS = 60 * 1000
)

var ErrOfferMissing = errors.New("community offer not found")

type OfferView struct {
	ID               string `json:"id"`
	State            string `json:"state"`
	Endpoint         string `json:"endpoint,omitempty"`
	MaxChecksPerHour int    `json:"maxChecksPerHour,omitempty"`
	ExpiresAt        int64  `json:"expiresAt"`
	Delivery         string `json:"delivery,omitempty"`
}

type accountOffer struct {
	OfferView
	probe, device, user, project, legacyRevision string
}

type offerHost struct {
	probe, device, user, email string
	eligible                   bool
}

type OfferAdminView struct {
	Endpoint         string           `json:"endpoint"`
	MaxChecksPerHour int              `json:"maxChecksPerHour"`
	EmailReady       bool             `json:"emailReady"`
	Probes           []offerAdminHost `json:"probes"`
}

type offerAdminHost struct {
	ID             string     `json:"id"`
	RecipientReady bool       `json:"recipientReady"`
	LegacyAccepted bool       `json:"legacyAccepted,omitempty"`
	Offer          *OfferView `json:"offer,omitempty"`
}

const offerHosts = `SELECT * FROM (
 SELECT 'pilot' AS probe,h.device,COALESCE(u.id,'') AS user_id,COALESCE(e.email,'') AS email,
        g.enabled AND h.held_from='' AS eligible
 FROM overline.community_host h JOIN overline.community_gate g USING(slot)
 LEFT JOIN overline.app_users u ON u.id=h.offer_user_id AND NOT u.suspended
 LEFT JOIN overline.app_emails e ON e.user_id=u.id AND e.verified>0
 WHERE h.guided AND h.stop_at=253402300799 AND h.state IN ('active','paused')
 UNION ALL
 SELECT c.id::text,c.device,u.id,COALESCE(e.email,''),true
 FROM overline.community_contributors c JOIN overline.app_users u ON u.id=c.user_id AND NOT u.suspended
 LEFT JOIN overline.app_emails e ON e.user_id=u.id AND e.verified>0
 WHERE c.ongoing AND c.state IN ('running','paused')
 ) hosts`

const accountOffers = `SELECT id::text,state,endpoint,max_checks_per_hour,expires,delivery_state,
 probe,device,user_id,project_revision::text,COALESCE(pilot_consent_revision::text,'')
 FROM overline.community_customer_offers`

const customerOfferLimit = int(3600 / customerInterval)

func scanOffer(row pgx.Row) (accountOffer, error) {
	var o accountOffer
	err := row.Scan(&o.ID, &o.State, &o.Endpoint, &o.MaxChecksPerHour, &o.ExpiresAt, &o.Delivery,
		&o.probe, &o.device, &o.user, &o.project, &o.legacyRevision)
	return o, err
}

func scanOfferHost(row pgx.Row) (offerHost, error) {
	var host offerHost
	err := row.Scan(&host.probe, &host.device, &host.user, &host.email, &host.eligible)
	return host, err
}

func canonicalOfferID(id string) bool {
	v, err := uuid.Parse(id)
	return err == nil && v.String() == id
}

func (o accountOffer) matches(host offerHost, project *customerProject) bool {
	return project != nil && project.Revision == o.project &&
		project.Endpoint == o.Endpoint && o.MaxChecksPerHour == customerOfferLimit &&
		host.user == o.user && host.device == o.device && host.probe == o.probe
}

func (o accountOffer) phase(host offerHost, project *customerProject, now int64) string {
	if o.State != "pending" && o.State != "accepted" {
		return o.State
	}
	if o.State == "pending" && (now >= o.ExpiresAt || project != nil && project.VerifiedUntil <= now) {
		return "expired"
	}
	if !o.matches(host, project) {
		return "superseded"
	}
	return o.State
}

func (o accountOffer) view(host offerHost, project *customerProject, now int64, admin bool) OfferView {
	v := o.OfferView
	v.State = o.phase(host, project, now)
	if v.State != "pending" && v.State != "accepted" {
		v.Endpoint, v.MaxChecksPerHour = "", 0
	}
	if !admin {
		v.Delivery = ""
	}
	return v
}

// AccountOffer uses the signed-in account, never any workspace context or the link
// itself, to authorize review. A legacy pilot is linked only with fresh device proof.
func (p *Pilot) AccountOffer(ctx context.Context, tx pgx.Tx, user string, raw []byte, reviewToken string) (any, error) {
	var cmd struct {
		Action string `json:"action"`
		ID     string `json:"id"`
		User   string `json:"user"`
		Proof  string `json:"proof"`
	}
	if !strict(raw, &cmd) {
		return nil, ErrInput
	}
	now := p.now().Unix()
	if cmd.Action == "link" && cmd.ID == "" && cmd.User != "" {
		if err := linkOfferAccount(ctx, tx, now, user, cmd.User, cmd.Proof, reviewToken); err != nil {
			return nil, err
		}
		return map[string]bool{"linked": true}, nil
	}
	if !canonicalOfferID(cmd.ID) || cmd.Proof != "" || cmd.User != "" ||
		cmd.Action != "view" && cmd.Action != "accept" && cmd.Action != "decline" && cmd.Action != "withdraw" {
		return nil, ErrInput
	}
	query := accountOffers + " WHERE id=$1::uuid AND user_id=$2"
	if cmd.Action != "view" {
		if _, err := lockSlot(ctx, tx); err != nil {
			return nil, err
		}
		query += " FOR UPDATE"
	}
	o, err := scanOffer(tx.QueryRow(ctx, query, cmd.ID, user))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrOfferMissing
	}
	if err != nil {
		return nil, err
	}
	host, err := scanOfferHost(tx.QueryRow(ctx, offerHosts+" WHERE probe=$1", o.probe))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	project, err := readCustomerProject(ctx, tx, false)
	if err != nil {
		return nil, err
	}
	if cmd.Action != "view" {
		phase := o.phase(host, project, now)
		if cmd.Action == "withdraw" && phase != "accepted" ||
			cmd.Action != "withdraw" && phase != "pending" ||
			cmd.Action == "accept" && (host.email == "" || !host.eligible || host.probe != "pilot" && p.contributorsDisabled) {
			return nil, ErrTransition
		}
		if err := o.decide(ctx, tx, now, cmd.Action); err != nil {
			return nil, err
		}
	}
	return o.view(host, project, now, false), nil
}

func linkOfferAccount(ctx context.Context, tx pgx.Tx, now int64, user, expectedHandle, claim, reviewToken string) error {
	_, validClaim := decode(claim, 32)
	_, validSession := decode(reviewToken, 32)
	if claim != "" && !validClaim {
		return ErrInput
	}
	s, err := lockSlot(ctx, tx)
	if err != nil {
		return err
	}
	if !s.enabled || !s.ongoing() || s.heldFrom != "" || s.state != "active" && s.state != "paused" {
		return ErrTransition
	}
	var linked bool
	err = tx.QueryRow(ctx, `SELECT COALESCE(h.offer_user_id=$1,false) FROM overline.community_host h
 JOIN overline.app_users u ON u.id=$1 AND u.handle=$2 AND NOT u.suspended
 JOIN overline.app_emails e ON e.user_id=u.id AND e.verified>0 WHERE h.slot`, user, expectedHandle).Scan(&linked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTransition
	}
	if err != nil || linked {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE overline.community_host SET offer_user_id=$1,review_hash=NULL,review_until=0,
 review_session_hash=NULL,review_session_id='',review_session_until=0 WHERE slot AND offer_user_id IS NULL AND
 (($2::boolean AND review_hash=$3 AND review_until>$6) OR
 ($4::boolean AND review_session_hash=$5 AND review_session_until>$6))`, user, validClaim, digest(claim), validSession, digest(reviewToken), now)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrTransition
	}
	return err
}

func (o *accountOffer) decide(ctx context.Context, tx pgx.Tx, now int64, action string) error {
	state := map[string]string{"accept": "accepted", "decline": "declined", "withdraw": "withdrawn"}[action]
	var legacy any
	if o.probe == "pilot" {
		switch action {
		case "accept":
			var revision string
			err := tx.QueryRow(ctx, `INSERT INTO overline.community_customer_consent(slot,device,state,account_offer_id) VALUES(true,$1,'accepted',$2::uuid)
 ON CONFLICT(slot) DO UPDATE SET device=excluded.device,state='accepted',revision=gen_random_uuid(),account_offer_id=excluded.account_offer_id
 WHERE overline.community_customer_consent.device=$1 AND overline.community_customer_consent.state IN ('declined','withdrawn')
 RETURNING revision::text`, o.device, o.ID).Scan(&revision)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrTransition
			}
			if err != nil {
				return err
			}
			legacy = revision
			if _, err := tx.Exec(ctx, `INSERT INTO overline.community_customer_audit(at,action,revision) VALUES($1,'accept',$2::uuid)`, now, o.ID); err != nil {
				return err
			}
		case "withdraw":
			s, err := lockSlot(ctx, tx)
			if err != nil {
				return err
			}
			ok, err := s.updateCustomerConsent(ctx, tx, now, "withdraw-customer-scope", consent{CustomerRevision: o.legacyRevision})
			if err == nil && !ok {
				return ErrTransition
			}
			if err != nil {
				return err
			}
			o.State = state
			return nil
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE overline.community_customer_offers SET state=$2,decided_at=$3,
 accepted_at=CASE WHEN $2='accepted' THEN $3 ELSE accepted_at END,
 pilot_consent_revision=COALESCE($4::uuid,pilot_consent_revision),
 delivery_state=CASE WHEN delivery_state='queued' THEN 'cancelled' ELSE delivery_state END,
 address=NULL,lease=NULL,lease_until=NULL WHERE id=$1::uuid`, o.ID, state, now, legacy)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrTransition
	}
	o.State = state
	return err
}

type offerAdminCommand struct {
	Action           string `json:"action"`
	Probe            string `json:"probe"`
	ID               string `json:"id"`
	Endpoint         string `json:"endpoint"`
	MaxChecksPerHour int    `json:"maxChecksPerHour"`
}

func (p *Pilot) AdminOffers(ctx context.Context, tx pgx.Tx, raw []byte) (OfferAdminView, string, string, error) {
	view := OfferAdminView{MaxChecksPerHour: customerOfferLimit, EmailReady: emaildelivery.Configured(), Probes: []offerAdminHost{}}
	var cmd offerAdminCommand
	now := p.now().Unix()
	if raw != nil {
		if !strict(raw, &cmd) || cmd.Probe != "pilot" && !canonicalOfferID(cmd.Probe) ||
			cmd.Action != "send" && cmd.Action != "resend" ||
			cmd.Action == "send" && cmd.ID != "" || cmd.Action == "resend" && !canonicalOfferID(cmd.ID) {
			return view, "", "", ErrInput
		}
		if !view.EmailReady {
			return view, "", "", ErrReviewEmailUnavailable
		}
		if _, err := lockSlot(ctx, tx); err != nil {
			return view, "", "", err
		}
	}
	project, err := readCustomerProject(ctx, tx, raw != nil)
	if err != nil {
		return view, "", "", err
	}
	if project != nil && project.VerifiedUntil > now {
		view.Endpoint = project.Endpoint
	}
	action, target := "", ""
	if raw != nil {
		if len(p.key) == 0 || view.Endpoint == "" || cmd.Endpoint != view.Endpoint || cmd.MaxChecksPerHour != customerOfferLimit {
			return view, "", "", ErrTransition
		}
		id, changed, err := p.sendAccountOffer(ctx, tx, cmd, project, now)
		if err != nil {
			return view, "", "", err
		}
		if changed {
			action, target = cmd.Action, id
		}
	}
	rows, err := tx.Query(ctx, offerHosts+" ORDER BY probe")
	if err != nil {
		return view, "", "", err
	}
	hosts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (offerHost, error) { return scanOfferHost(row) })
	if err != nil {
		return view, "", "", err
	}
	for _, host := range hosts {
		probe := offerAdminHost{ID: host.probe, RecipientReady: host.eligible &&
			(host.probe == "pilot" || !p.contributorsDisabled) && emaildelivery.CommunityReviewAddress(host.email)}
		last, err := latestAccountOffer(ctx, tx, host)
		if err == nil {
			v := last.view(host, project, now, true)
			probe.Offer = &v
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return view, "", "", err
		}
		if host.probe == "pilot" {
			consent, err := readCustomerScope(ctx, tx, host.device)
			if err != nil {
				return view, "", "", err
			}
			probe.LegacyAccepted = consent != nil && consent.State == "accepted"
		}
		view.Probes = append(view.Probes, probe)
	}
	return view, action, target, nil
}

func latestAccountOffer(ctx context.Context, tx pgx.Tx, host offerHost) (accountOffer, error) {
	return scanOffer(tx.QueryRow(ctx, accountOffers+` WHERE probe=$1 AND device=$2 AND user_id=$3
 ORDER BY created DESC,id DESC LIMIT 1`, host.probe, host.device, host.user))
}

func (p *Pilot) sendAccountOffer(ctx context.Context, tx pgx.Tx, cmd offerAdminCommand, project *customerProject, now int64) (string, bool, error) {
	host, err := scanOfferHost(tx.QueryRow(ctx, offerHosts+" WHERE probe=$1", cmd.Probe))
	if errors.Is(err, pgx.ErrNoRows) || err == nil &&
		(!host.eligible || host.probe != "pilot" && p.contributorsDisabled || !emaildelivery.CommunityReviewAddress(host.email)) {
		return "", false, ErrTransition
	}
	if err != nil {
		return "", false, err
	}
	current, err := latestAccountOffer(ctx, tx, host)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	ms := p.now().UnixMilli()
	if cmd.Action == "resend" {
		if current.ID != cmd.ID || current.phase(host, project, now) != "pending" {
			return "", false, ErrTransition
		}
		tag, err := tx.Exec(ctx, `UPDATE overline.community_customer_offers SET delivery_id=gen_random_uuid(),
 delivery_state='queued',address=$2,queued_at=$3,due=$3,attempts=0,lease=NULL,lease_until=NULL
 WHERE id=$1::uuid AND delivery_state<>'queued' AND queued_at<=$3::bigint-$4`, current.ID, host.email, ms, customerOfferResendMS)
		return current.ID, err == nil && tag.RowsAffected() == 1, err
	}
	if current.ID != "" {
		switch current.phase(host, project, now) {
		case "accepted", "pending":
			return current.ID, false, nil
		}
	}
	if host.probe == "pilot" {
		legacy, err := readCustomerScope(ctx, tx, host.device)
		if err != nil {
			return "", false, err
		}
		// Linking preserves an existing acceptance. Issuing a new account offer
		// retires a pending legacy offer so only the account can decide the new one.
		if legacy != nil && legacy.State == "accepted" && (current.ID == "" || current.legacyRevision != legacy.Revision) {
			return "", false, ErrTransition
		}
		if _, err := tx.Exec(ctx, `UPDATE overline.community_customer_consent SET state='withdrawn',revision=gen_random_uuid()
 WHERE slot AND device=$1 AND state IN ('pending','accepted')`, host.device); err != nil {
			return "", false, err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM overline.community_customer_jobs WHERE device=$1 AND measured IS NULL", host.device); err != nil {
			return "", false, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE overline.community_customer_offers SET state='superseded',
 delivery_state=CASE WHEN delivery_state='queued' THEN 'cancelled' ELSE delivery_state END,
 address=NULL,lease=NULL,lease_until=NULL WHERE probe=$1 AND state IN ('pending','accepted')`, host.probe); err != nil {
		return "", false, err
	}
	var id string
	// The slot lock serializes replacements, including those in the same millisecond.
	err = tx.QueryRow(ctx, `INSERT INTO overline.community_customer_offers(probe,device,user_id,project_revision,endpoint,
 max_checks_per_hour,state,created,expires,delivery_state,address,queued_at,due)
 VALUES($1,$2,$3,$4::uuid,$5,$6,'pending',
 GREATEST($7::bigint,(SELECT max(created)+1 FROM overline.community_customer_offers WHERE probe=$1)),
 $8,'queued',$9,$7,$7) RETURNING id::text`, host.probe, host.device,
		host.user, project.Revision, project.Endpoint, customerOfferLimit, ms, min(now+customerOfferLifetime, project.VerifiedUntil), host.email).Scan(&id)
	return id, err == nil, err
}
