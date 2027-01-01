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
	if action != "approve" && action != "promote" {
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
	if action == "promote" {
		if c.Ongoing || !c.WantsOngoing || c.phase(now) != "running" && c.phase(now) != "paused" {
			return ErrTransition
		}
		_, err = tx.Exec(ctx, "UPDATE overline.community_contributors SET ongoing=true WHERE id=$1::uuid", id)
		return err
	}
	if c.phase(now) != "pending" {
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

func declineApplication(ctx context.Context, tx pgx.Tx, now int64, id string) error {
	// Serialize with the browser opening a new application for the same account.
	if err := lockAdmission(ctx, tx, tentativeGate); err != nil {
		return err
	}
	var user string
	err := tx.QueryRow(ctx, `DELETE FROM overline.community_contributors
 WHERE id=$1::uuid AND state='pending' AND trial_ends>$2 RETURNING user_id`, id, now).Scan(&user)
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
