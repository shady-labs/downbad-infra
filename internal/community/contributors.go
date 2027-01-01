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

var (
	ErrApplicationsClosed   = errors.New("community applications closed")
	ErrApplicationsCapacity = errors.New("community applications at capacity")
)

type ContributorView struct {
	ID               string `json:"id,omitempty"`
	State            string `json:"state"`
	Checks           int    `json:"checks"`
	LastCheck        int64  `json:"lastCheck"`
	TrialEnds        int64  `json:"trialEnds"`
	Ongoing          bool   `json:"ongoing,omitempty"`
	WantsOngoing     bool   `json:"wantsOngoing,omitempty"`
	ApplicationsOpen bool   `json:"applicationsOpen"`
	AtCapacity       bool   `json:"atCapacity,omitempty"`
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

func (p *Pilot) ApplicationStatus(user string) ContributorView {
	return ContributorView{
		State: "none", ApplicationsOpen: p.admissionUntil(user, p.now().Unix()) != 0, SignedIn: user != "",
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
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "DELETE FROM overline.community_contributor_declines WHERE expires<=$1", now)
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
	v := p.ApplicationStatus(user)
	if raw != nil && (!strict(raw, &cmd) || cmd.Action == "" ||
		cmd.Action == "connect" && cmd.ID != "" ||
		cmd.Action != "connect" && (cmd.Locator != "" || cmd.ID == "")) {
		return v, ErrInput
	}
	now := p.now().Unix()
	if cmd.Action == "connect" {
		if err := p.beginApplication(ctx, tx, user, cmd.Locator, now); err != nil {
			return v, err
		}
	}
	query := contributors + " WHERE c.user_id=$1"
	if raw != nil {
		query += " FOR UPDATE OF c"
	}
	c, err := readContributor(tx.QueryRow(ctx, query, user))
	if errors.Is(err, pgx.ErrNoRows) && (cmd.Action == "" || cmd.Action == "remove") {
		return unpairedApplication(ctx, tx, v, user, cmd, now)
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
	if err != nil {
		return v, err
	}
	if c.phase(now) == "none" {
		return unpairedApplication(ctx, tx, v, user, cmd, now)
	}
	out, err := contributorActivity(ctx, tx, c, now)
	out.ApplicationsOpen, out.SignedIn = v.ApplicationsOpen, v.SignedIn
	if err == nil && out.State == "connecting" {
		out.AtCapacity, err = applicationCapacityReached(ctx, tx, now, true)
	}
	return out, err
}

func unpairedApplication(ctx context.Context, tx pgx.Tx, view ContributorView, user string, cmd applicationCommand, now int64) (ContributorView, error) {
	var id string
	err := tx.QueryRow(ctx, "SELECT id::text FROM overline.community_contributor_declines WHERE user_id=$1 AND expires>$2", user, now).Scan(&id)
	switch {
	case err == nil && cmd.Action == "remove":
		if id != cmd.ID {
			return view, ErrTransition
		}
		_, err = tx.Exec(ctx, "DELETE FROM overline.community_contributor_declines WHERE user_id=$1 AND id=$2::uuid", user, id)
	case err == nil:
		view.State, view.ID = "declined", id
	case errors.Is(err, pgx.ErrNoRows):
		err = nil
		if view.ApplicationsOpen {
			view.AtCapacity, err = applicationCapacityReached(ctx, tx, now, false)
		}
	}
	return view, err
}
