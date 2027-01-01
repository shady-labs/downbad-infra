package community

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"github.com/jackc/pgx/v5"
)

type envelope struct {
	Device    string `json:"device,omitempty"`
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}
type hostingMode struct {
	Version int    `json:"v"`
	Type    string `json:"type"`
	Device  string `json:"device"`
	Nonce   string `json:"nonce"`
	Issued  int64  `json:"issued"`
	Ongoing bool   `json:"ongoing"`
}
type assignment struct {
	Version int    `json:"v"`
	Type    string `json:"type"`
	Device  string `json:"device"`
	ID      string `json:"id"`
	Target  string `json:"target"`
	Issued  int64  `json:"issued"`
	Expires int64  `json:"expires"`
	Policy  string `json:"policy"`
}
type request struct {
	Version int    `json:"v"`
	Type    string `json:"type"`
	Device  string `json:"device"`
	ID      string `json:"id,omitempty"`
	Nonce   string `json:"nonce,omitempty"`
	reading
	Reserved int `json:"reservedKiB,omitempty"`
	Limit    int `json:"limitMiB,omitempty"`
}

func verifiedEnvelope(raw []byte) ([]byte, string, bool) {
	var env envelope
	if !strict(raw, &env) {
		return nil, "", false
	}
	device, ok := decode(env.Device, 32)
	sig, valid := decode(env.Signature, ed25519.SignatureSize)
	data, err := b64.DecodeString(env.Payload)
	if !ok || !valid || err != nil || !ed25519.Verify(device, data, sig) {
		return nil, "", false
	}
	return data, env.Device, true
}
func signed(raw []byte, path string) (request, bool) {
	var req request
	data, device, ok := verifiedEnvelope(raw)
	if !ok || !strict(data, &req) || req.Device != device || req.Type != path || req.Version != 1 {
		return req, false
	}
	return validateRequest(req, path != "result")
}
func signedBeta(raw []byte, path string) (betaRequest, bool) {
	var req betaRequest
	data, device, ok := verifiedEnvelope(raw)
	if !ok || !strict(data, &req) || req.Device != device || req.Type != path || req.Version != 2 {
		return req, false
	}
	_, ok = validateRequest(req.request, path != "beta-result")
	return req, ok && (req.Facts == nil || path == "beta-result" && req.Facts.valid(req.request))
}
func validateRequest(req request, poll bool) (request, bool) {
	if poll {
		_, ok := decode(req.Nonce, 16)
		return req, ok && req.Limit == 0 && req.Reserved == 0 && req.ID == "" && req.reading == (reading{At: req.At})
	}
	var ok bool
	if req.Limit < 0 || req.Limit > 128 || req.Reserved < 0 || req.Reserved > req.Limit*1024 {
		return req, false
	}
	if _, ok = decode(req.ID, 16); !ok || req.Nonce != "" || req.Total < 0 || req.Total > 8500 || req.First < 0 || req.First > req.Total {
		return req, false
	}
	switch req.Error {
	case "":
		return req, req.Status >= 100 && req.Status <= 599
	case "timeout", "tls", "network", "dns", "policy", "oversize":
		return req, req.Status == 0
	}
	return req, false
}
func (p *Pilot) worker(ctx context.Context, path string, raw []byte) (response, error) {
	var req request
	var facts *websiteFacts
	var ok bool
	if path == "beta-review" || path == "beta-poll" || path == "beta-result" {
		var beta betaRequest
		beta, ok = signedBeta(raw, path)
		req, facts = beta.request, beta.Facts
	} else {
		req, ok = signed(raw, path)
	}
	if !ok {
		return status(403), nil
	}
	if path == "pair" {
		var pilot bool
		if err := p.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM overline.community_host WHERE device=$1 OR locator=$2)", req.Device, locator(req.Device, req.Nonce)).Scan(&pilot); err != nil {
			return response{}, err
		}
		if !pilot {
			out, err := p.pairContributor(ctx, req)
			if out.code != 0 || err != nil {
				return out, err
			}
		}
		return p.bind(ctx, req)
	}
	// Unknown public keys cannot contend for a lease or inflate host counters.
	var known bool
	if err := p.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM overline.community_host WHERE device=$1 AND policy IN ($2,$3))", req.Device, Policy, ongoingPolicy).Scan(&known); err != nil {
		return response{}, err
	}
	if !known {
		return p.serveContributor(ctx, path, req)
	}
	if path == "trial-reopen" {
		return status(404), nil
	}
	return p.locked(ctx, func(tx pgx.Tx, s *slot, now int64) (response, error) {
		if !s.enabled || s.device != req.Device || s.policy != s.acceptedPolicy() || (s.state != "active" && s.state != "paused") || now >= s.stop {
			return status(410), nil
		}
		if req.At < now-30 || req.At > now+30 {
			return refused(ctx, tx)
		}
		if path == "mode" {
			return p.issue(hostingMode{1, "mode", req.Device, req.Nonce, now, s.ongoing()})
		}
		if path == "beta-review" {
			return p.issueReview(ctx, tx, s, now, req)
		}
		if path == "beta-result" {
			return recordCustomerResult(ctx, tx, s, now, req, facts)
		}
		if path == "result" {
			if s.heldFrom != "" || s.state != "active" || !s.window(now) {
				return refused(ctx, tx)
			}
			tag, err := tx.Exec(ctx, `UPDATE overline.community_jobs SET measured=$1,status=$2,first_ms=$3,total_ms=$4,category=$5
    WHERE id=$6 AND device=$7 AND NOT cancelled AND measured IS NULL AND issued<=$8 AND issued+$9>$8 AND issued<=$1+30`,
				req.At, req.Status, req.First, req.Total, req.Error, req.ID, req.Device, now, int64(lifetime))
			if err != nil {
				return response{}, err
			}
			if tag.RowsAffected() != 1 {
				return refused(ctx, tx)
			}
			return status(204), saveBudget(ctx, tx, req)
		}
		if req.At <= s.lastPoll {
			return status(204), nil
		}
		if _, err := tx.Exec(ctx, "UPDATE overline.community_host SET last_poll=$1 WHERE slot", req.At); err != nil {
			return response{}, err
		}
		if s.due(now) != now {
			return status(204), nil
		}
		if path == "beta-poll" {
			res, err := p.issueCustomer(ctx, tx, s, now)
			if err != nil || res.code != 0 {
				return res, err
			}
		}
		// One global slot, preserved across revocation and deletion. A minimum
		// spacing of 300s bounds every half-open rolling day to <= 288 jobs.
		job := assignment{1, "job", s.device, token(16), "p95-health", now, now + lifetime, Policy}
		if _, err := tx.Exec(ctx, "UPDATE overline.community_gate SET next_at=$1 WHERE slot", now+300); err != nil {
			return response{}, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO overline.community_jobs(id,device,issued)VALUES($1,$2,$3)", job.ID, s.device, now); err != nil {
			return response{}, err
		}
		return p.issue(job)
	})
}

func saveBudget(ctx context.Context, tx pgx.Tx, req request) error {
	if req.Limit == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, "UPDATE overline.community_host SET reserved_kib=$1,limit_mib=$2 WHERE slot", req.Reserved, req.Limit)
	return err
}

func (p *Pilot) issue(value any) (response, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return response{}, err
	}
	return response{200, envelope{Payload: b64.EncodeToString(payload), Signature: b64.EncodeToString(ed25519.Sign(p.key, payload))}, ""}, nil
}
func refused(ctx context.Context, tx pgx.Tx) (response, error) {
	_, err := tx.Exec(ctx, "UPDATE overline.community_gate SET refused=refused+1 WHERE slot")
	return status(409), err
}
