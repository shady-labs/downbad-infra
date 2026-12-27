#!/usr/bin/env bash
# Disposable native PostgreSQL for local browsing or integration checks.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."

for tool in go pg_config openssl mktemp; do
  command -v "$tool" >/dev/null || { echo "Missing local prerequisite: $tool" >&2; exit 1; }
done
pgbin=$(pg_config --bindir)
version=$(pg_config --version)
version=${version#PostgreSQL }
major=${version%%.*}
[[ $major =~ ^[0-9]+$ ]] && (( major >= 15 )) || {
  echo 'PostgreSQL 15 or newer is required; put its pg_config first on PATH.' >&2; exit 1;
}
for tool in initdb pg_ctl psql; do
  [[ -x "$pgbin/$tool" ]] || { echo "Missing PostgreSQL executable: $tool" >&2; exit 1; }
done
port=${DOWNBAD_LOCAL_DB_PORT:-55438}
apiport=${DOWNBAD_LOCAL_API_PORT:-4388}
[[ $port =~ ^[0-9]+$ ]] && (( port >= 1024 && port <= 65535 )) || {
  echo 'DOWNBAD_LOCAL_DB_PORT must be between 1024 and 65535.' >&2; exit 1;
}
[[ $apiport =~ ^[0-9]+$ ]] && (( apiport >= 1024 && apiport <= 65535 )) || {
  echo 'DOWNBAD_LOCAL_API_PORT must be between 1024 and 65535.' >&2; exit 1;
}
tmp=$(mktemp -d "${TMPDIR:-/tmp}/downbad-local.XXXXXX")
child=
cleanup() {
  if [[ -n "$child" ]]; then
    kill -TERM "$child" 2>/dev/null || true
    wait "$child" 2>/dev/null || true
  fi
  "$pgbin/pg_ctl" -D "$tmp/db" -m immediate -w stop >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

password=$(openssl rand -hex 24)
printf '%s\n' "$password" > "$tmp/password"
"$pgbin/initdb" -D "$tmp/db" -U postgres --pwfile="$tmp/password" \
  --auth-local=trust --auth-host=scram-sha-256 > "$tmp/init.log"
openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj /CN=localhost \
  -addext 'subjectAltName=IP:127.0.0.1' -keyout "$tmp/db/server.key" \
  -out "$tmp/db/server.crt" 2>/dev/null
cat >> "$tmp/db/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $port
unix_socket_directories = '$tmp'
ssl = on
EOF
# Only this fresh cluster is touched. TCP requires TLS and a generated password.
printf 'local all all trust\nhostssl all all 127.0.0.1/32 scram-sha-256\n' > "$tmp/db/pg_hba.conf"
"$pgbin/pg_ctl" -D "$tmp/db" -l "$tmp/postgres.log" -w start >/dev/null || {
  echo 'Local PostgreSQL could not start; check the selected port is free.' >&2; exit 1;
}
sql() {
  "$pgbin/psql" -Xq -v ON_ERROR_STOP=1 -h "$tmp" -p "$port" -U postgres -d cockblock_go_test "$@"
}
"$pgbin/psql" -Xq -v ON_ERROR_STOP=1 -h "$tmp" -p "$port" -U postgres -d postgres \
  -c 'CREATE DATABASE cockblock_go_test;'
sql <<SQL
CREATE ROLE overline_runtime LOGIN PASSWORD '$password';
SQL
for migration in supabase/migrations/00[1-8]_*.sql; do sql < "$migration"; done
sed -n '/^GRANT USAGE ON SCHEMA overline TO overline_runtime;/,/^\$permissions\$;/p' supabase/pilot.sql | sql
sql < supabase/setup-migrator.sql
sql <<< "ALTER ROLE overline_migrator LOGIN PASSWORD '$password';"

# Do not inherit provider credentials, remote probes, hosted database settings,
# Vercel flags or tick secrets. The existing ledger fixture applies migrations.
localenv=(env -i "PATH=$PATH" "HOME=$HOME" "TMPDIR=${TMPDIR:-/tmp}"
  "OVERLINE_DATABASE_CA=$(cat "$tmp/db/server.crt")"
  "OVERLINE_DATABASE_URL=postgresql://overline_runtime:$password@127.0.0.1:$port/cockblock_go_test"
  "OVERLINE_GO_TEST_DATABASE_URL=postgresql://overline_runtime:$password@127.0.0.1:$port/cockblock_go_test"
  "TEST_ADMIN_URL=postgresql://postgres:$password@127.0.0.1:$port/cockblock_go_test"
  "TEST_MIGRATOR_URL=postgresql://overline_migrator:$password@127.0.0.1:$port/cockblock_go_test"
  'OVERLINE_HOST=127.0.0.1' "PORT=$apiport" 'OVERLINE_APP_ORIGIN=http://localhost:3000'
  'OVERLINE_LOCAL_WORKER=1')
for name in GOCACHE GOMODCACHE; do
  if [[ -n ${!name:-} ]]; then localenv+=("$name=${!name}"); fi
done
"${localenv[@]}" go test -count=1 ./cmd/build -run '^TestLedger$'
echo "Fresh local database ready. API: http://localhost:$apiport · Web: http://localhost:3000"
echo 'Ctrl-C stops the process and deletes this disposable database. No email provider is configured.'
if (( $# == 0 )); then
  "${localenv[@]}" go build -o "$tmp/api" .
  set -- "$tmp/api"
fi
"${localenv[@]}" "$@" &
child=$!
wait "$child"
