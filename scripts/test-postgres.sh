#!/usr/bin/env bash
# Disposable, loopback-only fixture. No hosted credentials or scheduler.
set -euo pipefail
umask 077
tmp=$(mktemp -d)
db=
cleanup() {
  if [[ -n "$db" ]]; then docker rm -fv "$db" >/dev/null; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
password=$(openssl rand -hex 24)
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -addext 'subjectAltName=IP:127.0.0.1' -keyout "$tmp/server.key" -out "$tmp/server.crt" 2>/dev/null
db=$(docker run -d -p 127.0.0.1::5432 -e POSTGRES_PASSWORD="$password" \
  -e POSTGRES_DB=cockblock_go_test postgres:17-alpine@sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325)
for attempt in {1..60}; do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres -d cockblock_go_test >/dev/null; then break; fi
  sleep 1
done
for file in server.key server.crt; do
  docker exec -i -u postgres "$db" sh -c 'umask 077; cat > "$PGDATA/$1"' sh "$file" < "$tmp/$file"
done
sql() { docker exec -i "$db" psql -Xq -v ON_ERROR_STOP=1 -U postgres -d cockblock_go_test; }
sql <<SQL
ALTER SYSTEM SET ssl = on;
SELECT pg_reload_conf();
CREATE ROLE overline_runtime LOGIN PASSWORD '$password';
SQL
for migration in supabase/migrations/00[1-8]_*.sql; do sql < "$migration"; done
# Use the same runtime grants as the pilot without loading Vault or Cron.
sed -n '/^GRANT USAGE ON SCHEMA overline TO overline_runtime;/,/^\$permissions\$;/p' supabase/pilot.sql | sql
sql < supabase/setup-migrator.sql
sql <<< "ALTER ROLE overline_migrator LOGIN PASSWORD '$password';"
addr=$(docker port "$db" 5432/tcp)
[[ $addr =~ ^127\.0\.0\.1:[0-9]+$ ]]
export OVERLINE_DATABASE_CA
OVERLINE_DATABASE_CA=$(cat "$tmp/server.crt")
export TEST_ADMIN_URL="postgresql://postgres:$password@$addr/cockblock_go_test"
export TEST_MIGRATOR_URL="postgresql://overline_migrator:$password@$addr/cockblock_go_test"
export OVERLINE_GO_TEST_DATABASE_URL="postgresql://overline_runtime:$password@$addr/cockblock_go_test"
unset OVERLINE_GO_TEST_WORKER_ONLY
# Optional release rehearsal. Run only with a reviewed local revision.
if [[ -n ${PREVIOUS_API_REF:-} ]]; then
  mkdir "$tmp/previous"
  git archive "$PREVIOUS_API_REF" | tar -x -C "$tmp/previous"
  (cd "$tmp/previous" && go test -race -count=1 ./cmd/build -run '^TestLedger$')
  (cd "$tmp/previous" && go test -race -count=1 ./internal/service -run '^TestDeveloperLifecycle$')
  sql <<< "INSERT INTO overline.admin_audit(id,actor,action,target,detail,created) VALUES ('rehearsal','retired','enter','fixture','',1);"
  # Rehearse the import only when upgrading a pre-findings observation schema.
  if [[ -f "$tmp/previous/supabase/migrations/027_security_observations.sql" && ! -f "$tmp/previous/supabase/migrations/032_security_findings.sql" ]]; then
    sql <<'SQL'
INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES ('finding-rehearsal','fixture','fixture',1);
INSERT INTO overline.security_assets(workspace,id,environment,source,source_id,kind,name,owner,checks)
 VALUES ('finding-rehearsal','asset','test','synthetic','site','domain','test.invalid','ops','[]');
INSERT INTO overline.security_observations(workspace,id,asset_id,writer_id,version,event_id,rule,rule_version,observed_at,received_at,outcome,evidence_ref,expires_at)
 SELECT 'finding-rehearsal',i::text,'asset','retired',1,i::text,'tls','1',i,i,'fail',gen_random_uuid(),4 FROM generate_series(1,2) i;
SQL
  fi
fi
go test -race -count=1 -p 1 ./...
sql <<'SQL'
DO $$ BEGIN
 IF EXISTS (SELECT FROM overline.workspaces WHERE slug='finding-rehearsal') THEN
   IF NOT EXISTS (SELECT FROM overline.security_findings WHERE workspace='finding-rehearsal'
     AND first_seen=1 AND last_seen=2 AND failure_id='2' AND status='open')
   THEN RAISE EXCEPTION 'incorrect finding import'; END IF;
   DELETE FROM overline.workspaces WHERE slug='finding-rehearsal';
 END IF;
END $$;
SQL
# Rehearse a pilot bootstrap rerun on the new schema without persisting grants.
{
  echo 'BEGIN;'
  sed -n '/^GRANT USAGE ON SCHEMA overline TO overline_runtime;/,/^\$permissions\$;/p' supabase/pilot.sql
  cat <<'SQL'
DO $$ BEGIN
 IF has_table_privilege('overline_runtime','overline.community_gate','INSERT,DELETE') OR has_table_privilege('overline_runtime','overline.community_jobs','DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded community permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.website_observations','UPDATE,DELETE') OR
    has_table_privilege('overline_runtime','overline.security_baselines','UPDATE,DELETE') OR
    has_table_privilege('overline_runtime','overline.security_notification_routes','UPDATE') OR
    has_table_privilege('overline_runtime','overline.security_notifications','DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded security permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.security_findings','DELETE') OR
    has_table_privilege('overline_runtime','overline.security_finding_history','UPDATE,DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded finding permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.security_observations','UPDATE,DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded observation permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.security_assets','DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded inventory permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.monitor_servers','UPDATE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded link permissions'; END IF;
END $$;
ROLLBACK;
SQL
} | sql
if [[ -n ${PREVIOUS_API_REF:-} ]]; then
  # Roll back the executable only. Never roll back the schema.
  (cd "$tmp/previous"
   go test -race -count=1 -p 1 ./internal/identity ./internal/service -run '^(TestDeveloperLifecycle|TestAccountAndAdminLifecycle)$'
   OVERLINE_GO_TEST_WORKER_ONLY=1 go test -race -count=1 ./internal/worker -run '^TestScheduledCycle$')
  sql <<'SQL'
DO $$ BEGIN
 IF NOT EXISTS (SELECT FROM overline.admin_audit WHERE id='rehearsal' AND actor='retired' AND decision='allow')
 THEN RAISE EXCEPTION 'lost historical audit'; END IF;
END $$;
SQL
fi
OVERLINE_GO_TEST_WORKER_ONLY=1 go test -race -count=1 -v ./internal/worker
