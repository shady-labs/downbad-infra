package community

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// The browser receives only a random-looking public locator. The private key
// stays on the PC. Confirmation and a matching signed request are both required.
func locator(device, nonce string) string {
	return b64.EncodeToString(digest("p95-pair-v1." + device + "." + nonce))
}

func (p *Pilot) bind(ctx context.Context, req request) (response, error) {
	return p.locked(ctx, func(tx pgx.Tx, s *slot, now int64) (response, error) {
		if req.At < now-30 || req.At > now+30 {
			return status(409), nil
		}
		if !s.enabled || !s.guided || now >= s.stop {
			return status(410), nil
		}
		if s.state != "invited" {
			if s.device == req.Device && s.policy == s.acceptedPolicy() && (s.state == "active" || s.state == "paused") {
				return response{200, struct{}{}, ""}, nil
			}
			return status(410), nil
		}
		if now >= s.expires || now+lifetime >= s.stop {
			return status(410), nil
		}
		if s.session == "" || s.policy != s.acceptedPolicy() || s.locator == "" || now >= s.pairUntil || locator(req.Device, req.Nonce) != s.locator {
			return status(204), nil
		}
		_, err := tx.Exec(ctx, "UPDATE overline.community_host SET device=$1,state='active',locator='',pair_until=0,revision=gen_random_uuid() WHERE slot", req.Device)
		return response{200, struct{}{}, ""}, err
	})
}
