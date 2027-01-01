package community

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AdminApplications is called only by the fresh platform-admin handler, which
// also records successful mutations in its audit transaction.
func (p *Pilot) AdminApplications(ctx context.Context, tx pgx.Tx, raw []byte) (map[string]any, string, string, error) {
	var cmd struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	now := p.now().Unix()
	if raw != nil {
		if !strict(raw, &cmd) {
			return nil, "", "", ErrInput
		}
		id, err := uuid.Parse(cmd.ID)
		if err != nil || id.String() != cmd.ID {
			return nil, "", "", ErrInput
		}
		if err = p.changeApplication(ctx, tx, now, cmd.ID, cmd.Action); err != nil {
			return nil, "", "", err
		}
	}
	rows, err := tx.Query(ctx, contributors+" WHERE c.state<>'connecting' ORDER BY c.created,c.id")
	if err != nil {
		return nil, "", "", err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (contributor, error) { return readContributor(row) })
	if err != nil {
		return nil, "", "", err
	}
	probes := make([]ContributorView, 0, len(found))
	for _, c := range found {
		v, err := contributorActivity(ctx, tx, c, now)
		if err != nil {
			return nil, "", "", err
		}
		v.TrialSummary, err = trialSummary(ctx, tx, c, now)
		if err != nil {
			return nil, "", "", err
		}
		probes = append(probes, v)
	}
	return map[string]any{"probes": probes}, cmd.Action, cmd.ID, nil
}

func (p *Pilot) changeApplication(ctx context.Context, tx pgx.Tx, now int64, id, action string) error {
	if action == "decline" {
		return declineApplication(ctx, tx, now, id)
	}
	if action == "revoke" {
		tag, err := tx.Exec(ctx, "DELETE FROM overline.community_contributors WHERE id=$1::uuid", id)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrTransition
		}
		return err
	}
	if action != "approve" && action != "promote" && action != "retest" {
		return ErrInput
	}
	if p.contributorsDisabled || len(p.key) == 0 {
		return ErrApplicationsClosed
	}
	if _, err := contributorGate(ctx, tx); err != nil {
		return err
	}
	c, err := readContributor(tx.QueryRow(ctx, contributors+" WHERE c.id=$1::uuid FOR UPDATE OF c", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTransition
	}
	if err != nil {
		return err
	}
	now = p.now().Unix()
	phase := c.phase(now)
	if action == "retest" {
		if phase != "awaiting-review" {
			return ErrTransition
		}
		_, err = tx.Exec(ctx, "UPDATE overline.community_contributors SET review_state='retest' WHERE id=$1::uuid", id)
		return err
	}
	if action == "promote" {
		if c.reviewState != "legacy" || c.Ongoing || !c.WantsOngoing || phase != "running" && phase != "paused" {
			return ErrTransition
		}
		_, err = tx.Exec(ctx, "UPDATE overline.community_contributors SET ongoing=true WHERE id=$1::uuid", id)
		return err
	}
	if phase == "awaiting-review" {
		if c.WantsOngoing {
			return enableOngoing(ctx, tx, id, now)
		}
		_, err = tx.Exec(ctx, `UPDATE overline.community_contributors
 SET review_state='approved' WHERE id=$1::uuid`, id)
		return err
	}
	if c.reviewState != "legacy" || phase != "pending" {
		return ErrTransition
	}
	tag, err := tx.Exec(ctx, `UPDATE overline.community_contributors SET state='running' WHERE id=$1::uuid
 AND (SELECT count(*) FROM overline.community_contributors
 WHERE state IN ('running','paused') AND (ongoing OR trial_ends>$2))<$3`, id, now, contributorCapacity)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrApplicationsCapacity
	}
	return err
}

// The caller has locked both the ongoing capacity gate and this contributor.
func enableOngoing(ctx context.Context, tx pgx.Tx, id string, now int64) error {
	tag, err := tx.Exec(ctx, `UPDATE overline.community_contributors
 SET state=CASE WHEN state='paused' THEN 'paused' ELSE 'running' END,
 review_state='approved',ongoing=true,want_ongoing=true WHERE id=$1::uuid
 AND (SELECT count(*) FROM overline.community_contributors
 WHERE state IN ('running','paused') AND (ongoing OR review_state='legacy' AND trial_ends>$2))<$3`,
		id, now, contributorCapacity)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrApplicationsCapacity
	}
	return err
}

func declineApplication(ctx context.Context, tx pgx.Tx, now int64, id string) error {
	// Serialize with the browser opening a new application for the same account.
	if err := lockAdmission(ctx, tx, tentativeGate); err != nil {
		return err
	}
	var user string
	err := tx.QueryRow(ctx, `DELETE FROM overline.community_contributors
	WHERE id=$1::uuid AND (
	  review_state='legacy' AND state='pending' AND trial_ends>$2 OR
	  review_state IN ('trial','retest') AND trial_ends<=$2 AND trial_ends>$2-86400
	) RETURNING user_id`, id, now).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTransition
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM overline.community_contributor_declines WHERE user_id=$1", user); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO overline.community_contributor_declines(user_id,id,expires) VALUES($1,$2::uuid,$3)", user, id, now+2*trialWindow)
	return err
}

type trialLatency struct {
	Min    int     `json:"min"`
	Median float64 `json:"median"`
	Max    int     `json:"max"`
}

type contributorTrial struct {
	StartedAt   int64         `json:"startedAt"`
	EndsAt      int64         `json:"endsAt"`
	Expected    int           `json:"expected"`
	Attempted   int           `json:"attempted"`
	Succeeded   int           `json:"succeeded"`
	Failed      int           `json:"failed"`
	Missing     int           `json:"missing"`
	Latency     *trialLatency `json:"latencyMs,omitempty"`
	ReservedKiB *int          `json:"reservedKiB,omitempty"`
}

func trialSummary(ctx context.Context, tx pgx.Tx, c contributor, now int64) (*contributorTrial, error) {
	// After the existing observation retention window, do not recompute a
	// partial summary from the remaining rows.
	if c.trialStarted == 0 || now >= c.TrialEnds+trialWindow {
		return nil, nil
	}
	v := contributorTrial{
		StartedAt: c.trialStarted, EndsAt: c.TrialEnds,
		Attempted: c.trialAttempts, ReservedKiB: c.trialReserved,
	}
	elapsed := max(0, min(now, c.TrialEnds)-c.trialStarted)
	v.Expected = max(v.Attempted, int((elapsed+contributorInterval-1)/contributorInterval))
	var low, high *int
	var median *float64
	err := tx.QueryRow(ctx, `SELECT
 count(*) FILTER (WHERE status=200),
 count(*) FILTER (WHERE measured IS NOT NULL AND status<>200),
 min(duration_ms) FILTER (WHERE status=200),
 percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms) FILTER (WHERE status=200),
 max(duration_ms) FILTER (WHERE status=200)
 FROM overline.community_contributor_jobs WHERE contributor=$1::uuid AND issued>=$2 AND issued<$3`,
		c.ID, c.trialStarted, c.TrialEnds).Scan(&v.Succeeded, &v.Failed, &low, &median, &high)
	if err != nil {
		return nil, err
	}
	if low != nil && median != nil && high != nil {
		v.Latency = &trialLatency{Min: *low, Median: *median, Max: *high}
	}
	v.Missing = max(0, v.Expected-v.Succeeded-v.Failed)
	return &v, nil
}
