package worker

import (
	"testing"
	"time"
)

func TestMonitorNotificationRetirement(t *testing.T) {
	for action, change := range map[string]string{
		"rollout":    "UPDATE overline.runtime SET value=-1 WHERE key='website_security_start' AND $1::text<>''",
		"paused":     "UPDATE overline.monitors SET paused=true WHERE workspace=$1",
		"disabled":   "UPDATE overline.monitors SET website_enabled=false WHERE workspace=$1",
		"retargeted": "UPDATE overline.monitors SET target='https://other.invalid' WHERE workspace=$1",
		"deleted":    "DELETE FROM overline.monitors WHERE workspace=$1",
	} {
		t.Run(action, func(t *testing.T) {
			f := securityFixture(t)
			f.exec("UPDATE overline.monitors SET website_revision='site' WHERE workspace=$1")
			f.exec(`INSERT INTO overline.security_assets(workspace,id,environment,source,source_id,kind,name,owner,checks)
				VALUES ($1,'site','prod','uptime:iad1','api:site','service','site','workspace','[]')`)
			securityEvent(f, "site", "tls", "fail", "failed", 1)
			f.count("security_notifications", 2)
			clock := f.now.Add(time.Second)
			items, err := f.queue.ClaimDeliveries(f.ctx, f.workspace, clock, 1)
			if err != nil || len(items) != 1 {
				t.Fatal("expected an active site delivery", err)
			}
			opening := items[0].ID
			if allowed, err := items[0].CanSend(f.ctx); err != nil || !allowed {
				t.Fatal("active site denied", err)
			}
			if action == "rollout" {
				var start int64
				if err := f.pool.QueryRow(f.ctx, "SELECT value FROM overline.runtime WHERE key='website_security_start'").Scan(&start); err != nil {
					t.Fatal(err)
				}
				defer f.exec("UPDATE overline.runtime SET value=$2 WHERE key='website_security_start' AND $1::text<>''", start)
			}
			f.exec(change)
			if allowed, err := items[0].CanSend(f.ctx); err != nil || allowed {
				t.Fatal("retired site still eligible after claim", err)
			}

			// A member acknowledges and manually reopens the historical case.
			// History stays available but neither event may resume delivery.
			for _, transition := range [][2]string{{"acknowledged", "acknowledged"}, {"open", "reopened"}} {
				f.exec(`WITH changed AS (
					UPDATE overline.security_findings SET revision=revision+1,status=$2
					WHERE workspace=$1 AND asset_id='site' RETURNING workspace,id,revision,owner
				) INSERT INTO overline.security_finding_history(workspace,finding_id,revision,owner,actor,action,created)
					SELECT workspace,id,revision,owner,'user:fixture',$3,$4 FROM changed`, transition[0], transition[1], clock.UnixMilli())
			}
			f.count("security_finding_history", 3)
			f.count("security_notifications", 2)
			if action == "paused" || action == "disabled" {
				f.exec("UPDATE overline.monitors SET paused=false,website_enabled=true WHERE workspace=$1")
			}
			// A separate reporter in the same environment remains eligible.
			securityEvent(f, "prod", "tls", "fail", "external", 2)
			items, err = f.queue.ClaimDeliveries(f.ctx, f.workspace, clock.Add(2*time.Hour), 6)
			if err != nil || len(items) != 1 || items[0].Event != "security.opened" || items[0].ID == opening {
				t.Fatal("expected only independent source delivery", err)
			}
		})
	}
}
