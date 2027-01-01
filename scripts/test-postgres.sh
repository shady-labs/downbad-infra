#!/usr/bin/env bash
# Disposable, loopback-only fixture. No hosted credentials or scheduler.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
if (( $# != 0 )); then
  if [[ $# != 2 || -n ${PREVIOUS_API_REF:-} || ! $1 =~ ^\./[a-zA-Z0-9_/-]+$ || ! ${2:-} =~ ^Test[a-zA-Z0-9_]+(/[a-zA-Z0-9_-]+)*$ ]]; then
    echo "usage: $0 [./package TestName[/subtest]] (omit arguments for release rehearsal)" >&2
    exit 2
  fi
  go list "$1" >/dev/null
fi
command -v jq >/dev/null || { echo 'jq is required to verify test results' >&2; exit 2; }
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
SQL
source scripts/postgres-fixture.sh
addr=$(docker port "$db" 5432/tcp)
[[ $addr =~ ^127\.0\.0\.1:[0-9]+$ ]]
export OVERLINE_DATABASE_CA
OVERLINE_DATABASE_CA=$(cat "$tmp/server.crt")
export TEST_ADMIN_URL="postgresql://postgres:$password@$addr/cockblock_go_test"
export TEST_MIGRATOR_URL="postgresql://overline_migrator:$password@$addr/cockblock_go_test"
export OVERLINE_GO_TEST_DATABASE_URL="postgresql://overline_runtime:$password@$addr/cockblock_go_test"
unset OVERLINE_GO_TEST_WORKER_ONLY
# go test exits zero for a typo in -run and for skipped tests.
run_tests() {
  local required=$1 log="$tmp/results.json"
  shift
  if ! go test -json -race -count=1 -p 1 "$@" > "$log"; then
    jq -r 'select(.Action=="output" or .Action=="build-output") | .Output' "$log" >&2
    return 1
  fi
  jq -rs --arg required "$required" '
    map(select(.Test and (.Action=="pass" or .Action=="skip"))) as $events |
    [$events[] | select(.Action=="pass") | .Test] as $passed |
    [$events[] | select(.Action=="skip") | .Test] as $skipped |
    (($required | split("|")) - $passed) as $missing |
    "Passed \($passed|length) tests and subtests. Skipped \($skipped|length) \($skipped|join(", "))",
    if ($missing|length)>0 then error("Did not pass: \($missing|join(", "))")
    elif ($passed|length)==0 then error("No tests passed")
    elif ($skipped - ["TestRadarHTTPBaseline"] | length)>0 then error("Unexpected skip")
    else empty end' "$log"
}
worker='TestScheduledCycle|TestRemoteCoverage|TestScheduledEmail'
# Optional release rehearsal. Run only with a reviewed local revision.
if [[ -n ${PREVIOUS_API_REF:-} ]]; then
  mkdir "$tmp/previous"
  git archive "$PREVIOUS_API_REF" | tar -x -C "$tmp/previous"
  (cd "$tmp/previous" && run_tests TestLedger ./cmd/build -run '^TestLedger$')
  (cd "$tmp/previous" && run_tests TestDeveloperLifecycle ./internal/service -run '^TestDeveloperLifecycle$')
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
run_tests TestLedger ./cmd/build -run '^TestLedger$'
if (( $# )); then
  if [[ $1 == ./internal/worker && ${2%%/*} =~ ^($worker)$ ]]; then export OVERLINE_GO_TEST_WORKER_ONLY=1; fi
  if [[ $1 != ./cmd/build || $2 != TestLedger ]]; then
    # Go treats each slash-delimited name as its own regular expression.
    pattern=$(sed 's|/|$/^|g' <<< "$2")
    run_tests "$2" "$1" -run "^$pattern$"
  fi
  exit 0
fi
run_tests 'TestDeveloperLifecycle|TestAccountAndAdminLifecycle' ./... -skip "^(TestLedger|$worker)$"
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
 IF has_table_privilege('overline_runtime','overline.community_contributor_gate','INSERT,DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded contributor budget permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.community_contributor_declines','UPDATE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded contributor decline permissions'; END IF;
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
 IF has_table_privilege('overline_runtime','overline.organization_members','UPDATE') OR
    has_column_privilege('overline_runtime','overline.organization_members','user_id','UPDATE') OR
    has_column_privilege('overline_runtime','overline.organization_members','organization','UPDATE') OR
    has_column_privilege('overline_runtime','overline.organizations','slug','UPDATE') OR
    NOT has_column_privilege('overline_runtime','overline.organization_members','role','UPDATE')
 THEN RAISE EXCEPTION 'pilot bootstrap changed organization permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.organization_invitations','DELETE,UPDATE') OR
    has_column_privilege('overline_runtime','overline.organization_invitations','inviter','UPDATE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded invitation permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.oauth_decisions','UPDATE') OR
    has_table_privilege('overline_runtime','overline.oauth_tickets','UPDATE') OR
    has_column_privilege('overline_runtime','overline.oauth_tickets','resource','UPDATE') OR
    NOT has_column_privilege('overline_runtime','overline.oauth_tickets','spent','UPDATE')
 THEN RAISE EXCEPTION 'pilot bootstrap changed OAuth permissions'; END IF;
 IF has_table_privilege('overline_runtime','overline.organization_audit','UPDATE,DELETE')
 THEN RAISE EXCEPTION 'pilot bootstrap expanded organization audit permissions'; END IF;
END $$;
ROLLBACK;
SQL
} | sql
if [[ -n ${PREVIOUS_API_REF:-} ]]; then
  # Roll back the executable only. Never roll back the schema.
  (cd "$tmp/previous"
   run_tests 'TestDeveloperLifecycle|TestAccountAndAdminLifecycle' ./internal/identity ./internal/service -run '^(TestDeveloperLifecycle|TestAccountAndAdminLifecycle)$'
   OVERLINE_GO_TEST_WORKER_ONLY=1 run_tests TestScheduledCycle ./internal/worker -run '^TestScheduledCycle$')
  sql <<'SQL'
DO $$ BEGIN
 IF NOT EXISTS (SELECT FROM overline.admin_audit WHERE id='rehearsal' AND actor='retired' AND decision='allow')
 THEN RAISE EXCEPTION 'lost historical audit'; END IF;
END $$;
SQL
fi
OVERLINE_GO_TEST_WORKER_ONLY=1 run_tests "$worker" ./internal/worker -run "^($worker)$"
