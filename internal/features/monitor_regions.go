package features

import (
	"slices"

	"github.com/shady-labs/cockblock-api/internal/regional"
)

func (q *request) regionSettings(v *settings, prior object) {
	v.region, v.regionMode = regional.Default, "pinned"
	if prior != nil {
		v.region, _ = prior["region"].(string)
		v.regionMode, _ = prior["regionMode"].(string)
		v.secondaries, _ = prior["secondaryRegions"].([]string)
	}
	v.secondaries = slices.Clone(v.secondaries)
	mode, modeGiven := q.values["regionMode"]
	region, regionGiven := q.values["region"]
	secondaries, secondaryGiven := q.values["secondaryRegions"]
	if v.kind != "http" && (modeGiven || regionGiven || secondaryGiven) {
		q.check(bad("Only HTTP monitors support check locations."))
		return
	}

	available := regional.Available()
	if modeGiven {
		v.regionMode = q.choice("regionMode", mode, "auto", "pinned")
	}
	if regionGiven {
		if modeGiven && v.regionMode == "auto" {
			q.check(bad("Omit region when using Auto."))
		}
		next := q.choice("region", region, "iad1", "bom1", "sin1")
		if next != v.region && next != regional.Default && !slices.Contains(available, next) {
			q.check(bad("That check location is unavailable."))
		}
		v.region, v.regionMode = next, "pinned"
	}
	if secondaryGiven {
		values, ok := secondaries.([]any)
		if !ok || len(values) > 2 {
			q.check(bad("Choose up to two additional locations."))
			return
		}
		var selected []string
		for _, raw := range values {
			s := q.choice("secondaryRegions", raw, "iad1", "bom1", "sin1")
			if s == v.region || slices.Contains(selected, s) {
				q.check(bad("Choose distinct locations apart from the primary."))
				return
			}
			if s != regional.Default && !slices.Contains(v.secondaries, s) && !slices.Contains(available, s) {
				q.check(bad("That additional location is unavailable."))
				return
			}
			selected = append(selected, s)
		}
		v.secondaries = selected
	} else {
		// A legacy pin can promote an already-selected secondary.
		v.secondaries = slices.DeleteFunc(v.secondaries, func(s string) bool { return s == v.region })
	}
}

func (v settings) includesRemote() bool {
	return v.region != regional.Default || slices.ContainsFunc(v.secondaries, func(s string) bool { return s != regional.Default })
}

func (q *request) lockRegionCapacity() error {
	_, err := q.tx.Exec(q.ctx, "SELECT pg_advisory_xact_lock(205,1)")
	return err
}

func (q *request) configuredRegions(id string) ([]string, error) {
	var selected []string
	err := q.row(`SELECT ARRAY(SELECT region FROM overline.monitor_regions
 WHERE workspace=$1 AND monitor=$2 AND NOT auto_candidate ORDER BY region)`, id).Scan(&selected)
	return selected, err
}

func (q *request) removeObsoleteRegions(id string, v settings) error {
	return q.exec(`DELETE FROM overline.monitor_regions WHERE workspace=$1 AND monitor=$2
 AND (auto_candidate OR NOT(region=ANY(COALESCE($3::text[],'{}'::text[]))))`, id, v.secondaries)
}

func (q *request) saveMonitorRegions(item object, id string, v settings, now int64) error {
	if item["delhiCommunity"] != true {
		delete(item, "delhiCommunity")
	}
	if v.kind != "http" {
		delete(item, "region")
		delete(item, "regionMode")
		return nil
	}
	for _, region := range v.secondaries {
		if err := q.exec(`INSERT INTO overline.monitor_regions(workspace,monitor,region,due)
 VALUES($1,$2,$3,$4) ON CONFLICT(workspace,monitor,region) DO UPDATE SET lease=NULL,lease_until=NULL`, id, region, now); err != nil {
			return err
		}
	}
	if v.secondaries == nil {
		v.secondaries = []string{}
	}
	item["secondaryRegions"] = v.secondaries
	return nil
}
