package community

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

type websiteFacts struct {
	ValidUntil int64  `json:"validUntil"`
	TLS        string `json:"tls"`
	HSTS       *bool  `json:"hsts"`
	CSP        *bool  `json:"csp"`
	NoSniff    *bool  `json:"nosniff"`
	DNSDigest  string `json:"dnsDigest,omitempty"`
}

func (f *websiteFacts) valid(r request) bool {
	if f == nil {
		return true
	}
	if r.Error != "" || r.Status < 100 || f.ValidUntil <= r.At || f.ValidUntil > ongoingStop ||
		f.TLS != "1.2" && f.TLS != "1.3" || f.HSTS == nil || f.CSP == nil || f.NoSniff == nil {
		return false
	}
	if f.DNSDigest == "" {
		return true
	}
	_, ok := decode(f.DNSDigest, 32)
	return ok
}

type customerAssignment struct {
	assignment
	Scope string `json:"scope"`
}

type betaRequest struct {
	request
	Facts *websiteFacts `json:"facts,omitempty"`
}

type customerLease struct {
	workspace, monitor, endpoint, project, consent string
}

func currentCustomerLease(ctx context.Context, tx pgx.Tx, s *slot, now int64) (customerLease, error) {
	var l customerLease
	if !CustomerDispatchEnabled() || !s.ongoing() || !s.enabled || s.heldFrom != "" || s.state != "active" || !s.window(now) {
		return l, pgx.ErrNoRows
	}
	err := tx.QueryRow(ctx, `SELECT p.workspace,m.id,p.endpoint,p.revision::text,c.revision::text
 FROM overline.community_customer_project p JOIN overline.community_customer_consent c USING(slot)
 JOIN overline.monitors m ON m.workspace=p.workspace AND m.target=p.endpoint
 WHERE p.slot AND p.enabled AND p.verified_until>$2 AND c.device=$1 AND c.state='accepted'
   AND m.kind='http' AND m.delhi_community AND NOT m.paused
   AND (c.account_offer_id IS NULL OR EXISTS(
     SELECT 1 FROM overline.community_customer_offers o
     JOIN overline.community_host h ON h.device=o.device AND h.offer_user_id=o.user_id
     JOIN overline.app_users u ON u.id=o.user_id AND NOT u.suspended
     WHERE o.id=c.account_offer_id AND o.state='accepted' AND o.probe='pilot' AND o.device=c.device
       AND o.project_revision=p.revision AND o.endpoint=p.endpoint AND o.max_checks_per_hour=$3
   ))
 FOR SHARE OF p,c,m`, s.device, now, customerOfferLimit).Scan(&l.workspace, &l.monitor, &l.endpoint, &l.project, &l.consent)
	return l, err
}

// A customer assignment replaces one opportunity within the pilot's existing
// five-minute floor. The separate half-hour floor survives removal/readmission.
func (p *Pilot) issueCustomer(ctx context.Context, tx pgx.Tx, s *slot, now int64) (response, error) {
	l, err := currentCustomerLease(ctx, tx, s, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return response{}, nil
	}
	if err != nil {
		return response{}, err
	}
	if _, valid := customerTarget(l.endpoint); !valid {
		return response{}, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE overline.community_gate SET next_at=$1,customer_next_at=$2
 WHERE slot AND next_at<=$3 AND customer_next_at<=$3`, now+300, now+customerInterval, now)
	if err != nil || tag.RowsAffected() != 1 {
		return response{}, err
	}
	job := customerAssignment{assignment{2, "job", s.device, token(16), l.endpoint, now, now + lifetime, CustomerPolicy},
		b64.EncodeToString(digest(l.project + "\n" + l.monitor + "\n" + l.consent))}
	if _, err := tx.Exec(ctx, `INSERT INTO overline.community_customer_jobs(id,device,workspace,monitor,project_revision,consent_revision,issued)
 VALUES($1,$2,$3,$4,$5::uuid,$6::uuid,$7)`, job.ID, s.device, l.workspace, l.monitor, l.project, l.consent, now); err != nil {
		return response{}, err
	}
	return p.issue(job)
}

func recordCustomerResult(ctx context.Context, tx pgx.Tx, s *slot, now int64, req request, facts *websiteFacts) (response, error) {
	l, err := currentCustomerLease(ctx, tx, s, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return refused(ctx, tx)
	}
	if err != nil {
		return response{}, err
	}
	var evidence any
	if facts != nil {
		raw, err := json.Marshal(facts)
		if err != nil {
			return response{}, err
		}
		evidence = string(raw)
	}
	tag, err := tx.Exec(ctx, `UPDATE overline.community_customer_jobs SET measured=$1,status=$2,duration_ms=$3,facts=$4::jsonb
 WHERE id=$5 AND device=$6 AND workspace=$7 AND monitor=$8 AND project_revision=$9::uuid AND consent_revision=$10::uuid
   AND measured IS NULL AND issued<=$11 AND issued+$12>$11 AND $1>=issued AND $1<issued+$12`,
		req.At, req.Status, req.Total, evidence, req.ID, s.device, l.workspace, l.monitor, l.project, l.consent, now, int64(lifetime))
	if err != nil {
		return response{}, err
	}
	if tag.RowsAffected() != 1 {
		return refused(ctx, tx)
	}
	return status(204), saveBudget(ctx, tx, req)
}
