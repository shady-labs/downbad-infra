#!/bin/sh
# Read-only release rehearsal. No tokens, cookies, redirects, writes or CLI execution.
set -eu
case "${1-}" in
  '') extra='' ;;
  --include-api) extra='https://api.pninefive.xyz' ;;
  *) echo 'usage: sh scripts/check-service-routes.sh [--include-api]' >&2; exit 2 ;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
get() {
  status=$(curl -qsS --proto '=https' --connect-timeout 6 --max-time 15 -o "$tmp/body" -w '%{http_code}' "$origin$1")
  if [ "$status" != "$2" ]; then echo "$origin$1 returned $status, expected $2" >&2; exit 1; fi
}
pin=$(cat internal/cliinstall/SERVED_VERSION)
for origin in https://pninefive.xyz https://overline-pilot.vercel.app https://cockblock-api.vercel.app $extra; do
  get /health 200
  get /app/auth/session 200
  get /v1/monitors 401
  get /openapi.json 200
  grep -q '"openapi"' "$tmp/body"
  for ext in sh ps1; do
    get "/cli/install.$ext" 200
    sed "s/@VERSION@/$pin/g" "internal/cliinstall/install.$ext" > "$tmp/expected"
    cmp "$tmp/expected" "$tmp/body" >/dev/null || { echo "$origin installer .$ext differs from checked-out pin" >&2; exit 1; }
  done
  printf '%s: routes and both CLI installers match %s\n' "$origin" "$pin"
done
