package community

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

const (
	pairWindow          = 5 * 60
	trialWindow         = 24 * 60 * 60
	contributorCapacity = 5
	applicationCapacity = 25
)

var ErrApplicationsClosed = errors.New("community applications closed")

type ContributorView struct {
	ID               string `json:"id,omitempty"`
	State            string `json:"state"`
	Checks           int    `json:"checks"`
	LastCheck        int64  `json:"lastCheck"`
	TrialEnds        int64  `json:"trialEnds"`
	Ongoing          bool   `json:"ongoing,omitempty"`
	WantsOngoing     bool   `json:"wantsOngoing,omitempty"`
	ApplicationsOpen bool   `json:"applicationsOpen"`
	SignedIn         bool   `json:"signedIn"`
}

type contributor struct {
	ContributorView
	pairUntil, next, lastPoll int64
}

const contributors = `SELECT c.id::text,c.state,c.pair_until,c.trial_ends,c.ongoing,c.want_ongoing,c.next_at,c.last_poll
 FROM overline.community_contributors c JOIN overline.app_users u ON u.id=c.user_id AND NOT u.suspended`

func readContributor(row pgx.Row) (contributor, error) {
	var c contributor
	err := row.Scan(&c.ID, &c.State, &c.pairUntil, &c.TrialEnds, &c.Ongoing, &c.WantsOngoing, &c.next, &c.lastPoll)
	return c, err
}

func (c contributor) phase(now int64) string {
	if c.State == "connecting" && now >= c.pairUntil {
		return "none"
	}
	if !c.Ongoing && now >= c.TrialEnds {
		return "expired"
	}
	return c.State
}

func (p *Pilot) ApplicationStatus(signedIn bool) ContributorView {
	return ContributorView{
		State: "none", ApplicationsOpen: p.applicationsOpen && !p.contributorsDisabled && len(p.key) > 0,
		SignedIn: signedIn,
	}
}

func contributorActivity(ctx context.Context, tx pgx.Tx, c contributor, now int64) (ContributorView, error) {
	v := c.ContributorView
	v.State = c.phase(now)
	if v.Ongoing {
		v.TrialEnds = 0
	}
	err := tx.QueryRow(ctx, `SELECT count(measured) FILTER (WHERE measured>$2-86400),
 COALESCE(max(measured),0) FROM overline.community_contributor_jobs WHERE contributor=$1::uuid`, c.ID, now).Scan(&v.Checks, &v.LastCheck)
	return v, err
}

func contributorGate(ctx context.Context, tx pgx.Tx) (int64, error) {
	var next int64
	err := tx.QueryRow(ctx, "SELECT next_at FROM overline.community_contributor_gate WHERE slot FOR UPDATE").Scan(&next)
	return next, err
}

func pruneContributors(ctx context.Context, tx pgx.Tx, now int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM overline.community_contributors
 WHERE (state='connecting' AND pair_until<=$1) OR (NOT ongoing AND trial_ends<=$1-86400)`, now)
	return err
}

type applicationCommand struct {
	Action  string `json:"action"`
	ID      string `json:"id"`
	Locator string `json:"locator"`
}

// Application uses the signed-in user, regardless of the workspace selection.
// It exposes no account ID, pairing locator, device key or network address.
func (p *Pilot) Application(ctx context.Context, tx pgx.Tx, user string, raw []byte) (ContributorView, error) {
	var cmd applicationCommand
	v := p.ApplicationStatus(true)
	if raw != nil && (!strict(raw, &cmd) || cmd.Action == "" ||
		cmd.Action == "connect" && cmd.ID != "" ||
		cmd.Action != "connect" && (cmd.Locator != "" || cmd.ID == "")) {
		return v, ErrInput
	}
	now := p.now().Unix()
	if cmd.Action == "connect" {
		if _, ok := decode(cmd.Locator, 32); !ok {
			return v, ErrInput
		}
		if !v.ApplicationsOpen {
			return v, ErrApplicationsClosed
		}
		if _, err := contributorGate(ctx, tx); err != nil {
			return v, err
		}
		if err := pruneContributors(ctx, tx, now); err != nil {
			return v, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO overline.community_contributors(user_id,locator_hash,state,created,pair_until,trial_ends)
 SELECT $1,$2,'connecting',$3,$4,$5
 WHERE (SELECT count(*) FROM overline.community_contributors)<$6
 AND NOT EXISTS (SELECT 1 FROM overline.community_host WHERE locator=$7)
 ON CONFLICT DO NOTHING`, user, digest(cmd.Locator), now, now+pairWindow, now+trialWindow-pairWindow, applicationCapacity, cmd.Locator)
		if err != nil {
			return v, err
		}
		if tag.RowsAffected() != 1 {
			// Retry the same submission after a lost response without extending it.
			var same bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.community_contributors
 WHERE user_id=$1 AND locator_hash=$2 AND pair_until>$3)`, user, digest(cmd.Locator), now).Scan(&same)
			if err != nil {
				return v, err
			}
			if !same {
				return v, ErrTransition
			}
		}
	}
	query := contributors + " WHERE c.user_id=$1"
	if raw != nil {
		query += " FOR UPDATE OF c"
	}
	c, err := readContributor(tx.QueryRow(ctx, query, user))
	if errors.Is(err, pgx.ErrNoRows) && (cmd.Action == "" || cmd.Action == "remove") {
		return v, nil
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = ErrTransition
		}
		return v, err
	}
	if cmd.ID != "" && c.ID != cmd.ID {
		return v, ErrTransition
	}
	switch cmd.Action {
	case "", "connect":
	case "remove":
		_, err = tx.Exec(ctx, "DELETE FROM overline.community_contributors WHERE id=$1::uuid", c.ID)
		return v, err
	case "pause":
		if c.phase(now) != "running" {
			return v, ErrTransition
		}
		c.State = "paused"
		if _, err = tx.Exec(ctx, "UPDATE overline.community_contributors SET state='paused' WHERE id=$1::uuid", c.ID); err == nil {
			_, err = tx.Exec(ctx, "DELETE FROM overline.community_contributor_jobs WHERE contributor=$1::uuid AND measured IS NULL", c.ID)
		}
	case "resume":
		if c.phase(now) != "paused" {
			return v, ErrTransition
		}
		c.State = "running"
		_, err = tx.Exec(ctx, "UPDATE overline.community_contributors SET state='running' WHERE id=$1::uuid", c.ID)
	case "request-ongoing":
		if c.phase(now) != "running" && c.phase(now) != "paused" || c.Ongoing {
			return v, ErrTransition
		}
		c.WantsOngoing = true
		_, err = tx.Exec(ctx, "UPDATE overline.community_contributors SET want_ongoing=true WHERE id=$1::uuid", c.ID)
	default:
		return v, ErrInput
	}
	if err != nil || c.phase(now) == "none" {
		return v, err
	}
	out, err := contributorActivity(ctx, tx, c, now)
	out.ApplicationsOpen, out.SignedIn = v.ApplicationsOpen, v.SignedIn
	return out, err
}
