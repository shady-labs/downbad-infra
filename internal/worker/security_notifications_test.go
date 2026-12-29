package worker

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/outbox"
)

func securityFixture(t *testing.T) *fixture {
	t.Helper()
	f := setup(t)
	f.seed()
	f.exec(`INSERT INTO overline.security_assets(workspace,id,environment,source,source_id,kind,name,owner,checks)
 SELECT $1,env,env,'fixture','site','domain','private.example.invalid','sensitive-owner',
 '[{"name":"tls","supported":true,"enabled":true,"freshForSeconds":300}]'::jsonb FROM unnest(ARRAY['prod','dev']) env`)
	f.exec(`INSERT INTO overline.security_notification_routes(workspace,subscription,environment,minimum_severity,actor,created)
 VALUES ($1,'hook','prod','high','user:fixture',0)`)
	return f
}

func securityEvent(f *fixture, env, rule, outcome, event string, delta int64) {
	f.t.Helper()
	f.exec(`INSERT INTO overline.security_observations(workspace,id,asset_id,writer_id,version,event_id,rule,rule_version,observed_at,received_at,outcome,evidence_ref,expires_at)
 VALUES ($1,gen_random_uuid()::text,$2,'private-writer',1,$3,$4,'v1',$5,$5,$6,gen_random_uuid(),$5::bigint+86400000)
 ON CONFLICT (workspace,asset_id,event_id) DO NOTHING`, env, event, rule, f.now.UnixMilli()-1000+delta, outcome)
}

func TestSecurityNotificationsTransitions(t *testing.T) {
	f := securityFixture(t)
	securityEvent(f, "dev", "tls", "fail", "another-environment", 0)
	securityEvent(f, "prod", "dns", "fail", "too-low", 0)
	f.count("security_notifications", 0)
	securityEvent(f, "prod", "tls", "fail", "first", 1)
	securityEvent(f, "prod", "tls", "fail", "first", 1)
	securityEvent(f, "prod", "tls", "fail", "repeat", 2)
	f.count("security_notifications", 2) // opening + one scheduled escalation
	f.count("outbox", 0)
	clock := f.now.Add(time.Second)
	var events []outbox.Delivery
	d := outbox.Dispatcher{Queue: f.queue, Now: func() time.Time { return clock },
		Send: func(ctx context.Context, item outbox.Delivery) outbox.Result {
			events = append(events, item)
			return outbox.Result{OK: len(events) > 1, Detail: "synthetic response"}
		}}
	run := func(want int, event string) {
		t.Helper()
		if err := d.Run(f.ctx, f.workspace); err != nil {
			t.Fatal(err)
		}
		if len(events) != want || events[want-1].Event != "security."+event {
			t.Fatalf("delivery count %d, want %d and %s", len(events), want, event)
		}
	}
	run(1, "opened")
	run(1, "opened")
	clock = clock.Add(31 * time.Second)
	run(2, "opened")
	if events[0].ID != events[1].ID || events[0].Payload != events[1].Payload || events[1].Attempts != 1 {
		t.Fatal("lost retry identity")
	}
	var payload map[string]string
	if json.Unmarshal([]byte(events[0].Payload), &payload) != nil || len(payload) != 5 ||
		payload["deliveryId"] != events[0].ID || payload["severity"] != "high" || payload["event"] != "security.opened" ||
		!strings.HasPrefix(payload["evidencePath"], "/v1/findings/") || payload["time"] == "" || strings.Contains(events[0].Payload, "private") {
		t.Fatal("leaking or invalid security payload")
	}
	clock = clock.Add(time.Hour)
	run(3, "escalated")
	run(3, "escalated")
	securityEvent(f, "prod", "tls", "pass", "recovery", 3)
	securityEvent(f, "prod", "tls", "fail", "recurrence", 4)
	run(4, "recovered")
	run(5, "reopened")
	if events[2].ID == events[1].ID || events[2].ID == events[3].ID || events[3].ID == events[4].ID {
		t.Fatal("event history merged")
	}
	f.count("security_notifications", 5)
}

func TestSecurityNotificationsCancel(t *testing.T) {
	for _, action := range []string{"disable", "change", "withdraw", "acknowledge", "resolve"} {
		t.Run(action, func(t *testing.T) {
			f := securityFixture(t)
			securityEvent(f, "prod", "tls", "fail", "first", 0)
			clock := f.now.Add(time.Second)
			claim := func(want int) []outbox.Delivery {
				t.Helper()
				items, err := f.queue.ClaimDeliveries(f.ctx, f.workspace, clock, 1)
				if err != nil || len(items) != want {
					t.Fatalf("claimed %d, want %d, err %v", len(items), want, err)
				}
				return items
			}
			opening := claim(1)[0]
			claim(0)
			switch action {
			case "disable":
				f.exec("UPDATE overline.subscriptions SET enabled=false WHERE workspace=$1")
				f.exec("UPDATE overline.subscriptions SET enabled=true WHERE workspace=$1")
			case "change":
				f.exec("UPDATE overline.subscriptions SET url='https://other.invalid' WHERE workspace=$1")
			case "withdraw":
				f.exec("DELETE FROM overline.security_notification_routes WHERE workspace=$1")
			case "acknowledge", "resolve":
				if ok, err := f.queue.FinishDelivery(f.ctx, f.workspace, opening, outbox.Completion{State: "delivered", Attempts: 1, Due: clock}); !ok || err != nil {
					t.Fatal("opening completion", err)
				}
				if action == "acknowledge" {
					f.exec(`WITH ack AS (UPDATE overline.security_findings SET status='acknowledged',revision=revision+1 WHERE workspace=$1 RETURNING *)
       INSERT INTO overline.security_finding_history(workspace,finding_id,revision,action,actor,created,owner)
       SELECT workspace,id,revision,'acknowledged','user:fixture',$2,owner FROM ack`, clock.UnixMilli())
				} else {
					securityEvent(f, "prod", "tls", "pass", "pass", 1)
				}
				clock = clock.Add(2 * time.Hour)
				if action == "resolve" && claim(1)[0].Event != "security.recovered" {
					t.Fatal("incorrect event after recovery")
				}
				claim(0)
				return
			}
			f.count("security_notification_routes", 0)
			if allowed, err := opening.CanSend(f.ctx); err != nil || allowed {
				t.Fatal("revoked delivery still valid", err)
			}
			if ok, err := f.queue.FinishDelivery(f.ctx, f.workspace, opening, outbox.Completion{State: "queued", Attempts: 1, Due: clock}); ok || err != nil {
				t.Fatal("revoked lease accepted", err)
			}
			clock = clock.Add(2 * time.Hour)
			claim(0)
		})
	}
}

// Exercise opt-out with a concurrent recovery already waiting on the same
// subscription. The recovery must neither hold the escalation lock nor
// enqueue delivery via the consent snapshot it saw before the wait.
func TestSecurityNotificationsConcurrentWithdrawal(t *testing.T) {
	f := securityFixture(t)
	securityEvent(f, "prod", "tls", "fail", "expired", 0)
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err := tx.Exec(f.ctx, `SELECT id FROM overline.subscriptions WHERE workspace=$1 AND id='hook' FOR UPDATE`, f.workspace); err != nil {
		t.Fatal(err)
	}
	conn, err := f.pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	pid := conn.Conn().PgConn().PID()
	done := make(chan error, 1)
	go func() {
		defer conn.Release()
		_, err := conn.Exec(f.ctx, `INSERT INTO overline.security_observations(workspace,id,asset_id,writer_id,version,event_id,rule,rule_version,observed_at,received_at,outcome,evidence_ref,expires_at)
 VALUES ($1,gen_random_uuid()::text,'prod','private-writer',1,'renewal','tls','v1',$2,$2,'pass',gen_random_uuid(),$2::bigint+86400000)`, f.workspace, f.now.UnixMilli())
		done <- err
	}()
	for {
		var waiting bool
		if err := tx.QueryRow(f.ctx, "SELECT pg_backend_pid()=ANY(pg_blocking_pids($1))", int(pid)).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("recovery skipped subscription lock: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if _, err := tx.Exec(f.ctx, "DELETE FROM overline.security_notification_routes WHERE workspace=$1", f.workspace); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.count("security_notifications", 2)
	var cancelled int
	if err := f.pool.QueryRow(f.ctx, "SELECT count(*) FROM overline.security_notifications WHERE workspace=$1 AND state='cancelled'", f.workspace).Scan(&cancelled); err != nil || cancelled != 2 {
		t.Fatal("withdrawal left active deliveries", err)
	}
}
