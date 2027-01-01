package community

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/emaildelivery"
	"github.com/shady-labs/cockblock-api/internal/monitorapi"
	"golang.org/x/net/publicsuffix"
)

const CustomerPolicy = "delhi-customer-1"
const customerInterval = monitorapi.DelhiInterval
const proofLifetime int64 = 7 * 24 * 3600

// Admission, consent, and both customer selections are independently required.
func CustomerDispatchEnabled() bool {
	return monitorapi.DelhiDispatchEnabled()
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func customerTarget(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 300 || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() ||
		u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || raw != "https://"+u.Host+u.Path ||
		!slices.Contains([]string{"/health", "/healthz", "/readyz"}, u.Path) {
		return "", false
	}
	h := u.Host
	if len(h) > 253 || !strings.Contains(h, ".") {
		return "", false
	}
	for _, label := range strings.Split(h, ".") {
		if !dnsLabel.MatchString(label) {
			return "", false
		}
	}
	suffix, icann := publicsuffix.PublicSuffix(h)
	return h, icann && h != suffix
}

func customerProof(workspace, endpoint string) string {
	return "pninefive-delhi=" + b64.EncodeToString(digest(workspace+"\n"+endpoint))
}

func (p *Pilot) verifyCustomerProject(ctx context.Context, workspace, endpoint string) error {
	host, valid := customerTarget(endpoint)
	if !valid || workspace == "" || len(workspace) > 100 {
		return ErrInput
	}
	ctx, stop := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer stop()
	lookup := p.lookupTXT
	if lookup == nil {
		lookup = net.DefaultResolver.LookupTXT
	}
	records, err := lookup(ctx, "_pninefive-delhi."+host+".")
	if err != nil || !slices.Contains(records, customerProof(workspace, endpoint)) {
		return ErrTransition
	}
	return nil
}

type customerProject struct {
	Workspace     string `json:"workspace"`
	Endpoint      string `json:"endpoint"`
	Enabled       bool   `json:"enabled"`
	VerifiedUntil int64  `json:"verifiedUntil"`
	Revision      string `json:"-"`
}

type customerScope struct {
	State            string `json:"state"`
	Revision         string `json:"revision"`
	Endpoint         string `json:"endpoint"`
	MaxChecksPerHour int    `json:"maxChecksPerHour"`
}

func readCustomerProject(ctx context.Context, tx pgx.Tx, lock bool) (*customerProject, error) {
	stmt := `SELECT workspace,endpoint,enabled,verified_until,revision::text FROM overline.community_customer_project WHERE slot`
	if lock {
		stmt += " FOR UPDATE"
	}
	var project customerProject
	err := tx.QueryRow(ctx, stmt).Scan(&project.Workspace, &project.Endpoint, &project.Enabled, &project.VerifiedUntil, &project.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &project, err
}

func readCustomerScope(ctx context.Context, tx pgx.Tx, device string) (*customerScope, error) {
	scope := customerScope{MaxChecksPerHour: int(3600 / customerInterval)}
	err := tx.QueryRow(ctx, `SELECT c.state,c.revision::text,p.endpoint FROM overline.community_customer_consent c
 JOIN overline.community_customer_project p USING(slot) WHERE c.slot AND c.device=$1`, device).Scan(&scope.State, &scope.Revision, &scope.Endpoint)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &scope, err
}

func customerAdminAction(action string) bool {
	switch action {
	case "admit-customer-project", "remove-customer-project", "offer-customer-scope", "email-customer-scope", "disable-customer-scope":
		return true
	}
	return false
}

func (s slot) changeCustomer(ctx context.Context, tx pgx.Tx, now int64, cmd adminCommand, ready bool) error {
	if cmd.Revision != s.version() {
		return ErrTransition
	}
	if !cmd.Confirmed || cmd.SkipTrial || cmd.Stop != 0 {
		return ErrInput
	}
	current, err := readCustomerProject(ctx, tx, true)
	if err != nil {
		return err
	}
	switch cmd.Action {
	case "admit-customer-project":
		if !ready {
			return ErrTransition
		}
		if current == nil {
			tag, err := tx.Exec(ctx, `INSERT INTO overline.community_customer_project(slot,workspace,endpoint,verified_until)
 SELECT true,slug,$2,$3 FROM overline.workspaces WHERE slug=$1 AND slug<>'demo'`, cmd.Workspace, cmd.Endpoint, now+proofLifetime)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrTransition
			}
		} else {
			if current.Workspace != cmd.Workspace || current.Endpoint != cmd.Endpoint {
				return ErrTransition
			}
			if _, err = tx.Exec(ctx, "UPDATE overline.community_customer_project SET verified_until=$1 WHERE slot", now+proofLifetime); err != nil {
				return err
			}
		}
	case "remove-customer-project":
		if current == nil || cmd.Workspace != current.Workspace || cmd.Endpoint != "" {
			return ErrTransition
		}
		if _, err = tx.Exec(ctx, "UPDATE overline.monitors SET delhi_community=false WHERE workspace=$1 AND delhi_community", current.Workspace); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM overline.community_customer_jobs WHERE workspace=$1", current.Workspace); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM overline.community_customer_project WHERE slot"); err != nil {
			return err
		}
	case "offer-customer-scope", "email-customer-scope":
		if !ready || !s.ongoing() || !s.enabled || s.heldFrom != "" || s.state != "active" && s.state != "paused" || current == nil || current.VerifiedUntil <= now || cmd.Workspace != "" || cmd.Endpoint != "" {
			return ErrTransition
		}
		if _, valid := decode(s.device, 32); !valid {
			return ErrTransition
		}
		var accountOfferPending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.community_customer_offers
 WHERE probe='pilot' AND device=$1 AND project_revision=$2::uuid AND state='pending' AND expires>$3)`,
			s.device, current.Revision, now).Scan(&accountOfferPending); err != nil {
			return err
		}
		if accountOfferPending {
			return ErrTransition
		}
		if cmd.Action == "offer-customer-scope" {
			tag, err := tx.Exec(ctx, `INSERT INTO overline.community_customer_consent(slot,device,state) VALUES(true,$1,'pending')
 ON CONFLICT(slot) DO UPDATE SET device=excluded.device,state='pending',revision=gen_random_uuid(),account_offer_id=NULL
 WHERE overline.community_customer_consent.state IN ('declined','withdrawn')`, s.device)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrTransition
			}
		}
		if cmd.Recipient != "" {
			queued, err := emaildelivery.QueueCommunityReview(ctx, tx, cmd.Recipient, time.Unix(now, 0))
			if err != nil {
				return err
			}
			if !queued {
				return ErrTransition
			}
		}
	case "disable-customer-scope":
		if cmd.Workspace != "" || cmd.Endpoint != "" {
			return ErrInput
		}
		tag, err := tx.Exec(ctx, "UPDATE overline.community_customer_consent SET state='withdrawn',revision=gen_random_uuid() WHERE slot AND state IN ('pending','accepted')")
		if err != nil {
			return err
		}
		offers, err := tx.Exec(ctx, `UPDATE overline.community_customer_offers SET state='withdrawn',decided_at=$2,
 delivery_state=CASE WHEN delivery_state='queued' THEN 'cancelled' ELSE delivery_state END,
 address=NULL,lease=NULL,lease_until=NULL WHERE probe='pilot' AND device=$1 AND state IN ('pending','accepted')`, s.device, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 && offers.RowsAffected() == 0 {
			return ErrTransition
		}
		if _, err = tx.Exec(ctx, "DELETE FROM overline.community_customer_jobs"); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE overline.community_host SET revision=gen_random_uuid() WHERE slot")
	return err
}

func (s slot) updateCustomerConsent(ctx context.Context, tx pgx.Tx, now int64, action string, req consent) (bool, error) {
	if !s.ongoing() || s.state != "active" && s.state != "paused" {
		return false, nil
	}
	before, after := "pending", "declined"
	switch action {
	case "accept-customer-scope":
		after = "accepted"
		if !s.enabled || s.heldFrom != "" || req.Policy != CustomerPolicy || !req.Consent {
			return false, nil
		}
	case "withdraw-customer-scope":
		before, after = "accepted", "withdrawn"
	}
	tag, err := tx.Exec(ctx, `UPDATE overline.community_customer_consent SET state=$1,revision=gen_random_uuid()
 WHERE slot AND device=$2 AND revision::text=$3 AND state=$4`, after, s.device, req.CustomerRevision, before)
	if err != nil || tag.RowsAffected() != 1 {
		return false, err
	}
	if after == "withdrawn" {
		if _, err = tx.Exec(ctx, "DELETE FROM overline.community_customer_jobs"); err != nil {
			return false, err
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.community_customer_offers SET state='withdrawn',decided_at=$2
 WHERE probe='pilot' AND pilot_consent_revision=$1::uuid AND state='accepted'`, req.CustomerRevision, now); err != nil {
			return false, err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.community_customer_audit(at,action,revision)
 VALUES (extract(epoch from clock_timestamp())::bigint,$1,$2::uuid)`, strings.TrimSuffix(action, "-customer-scope"), req.CustomerRevision)
	return err == nil, err
}
