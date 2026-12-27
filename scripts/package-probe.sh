#!/bin/sh
# Run from the repository root. Only stage the dependency closure of cmd/probe.
set -eu
case "${1-}" in bom1|sin1) ;; *) exit 2;; esac
# macOS can ignore TMPDIR unless the template includes an explicit path.
base=${TMPDIR:-/tmp}
out=$(mktemp -d "${base%/}/pninefive-probe.XXXXXXXX")
cp go.mod go.sum "$out/"
cp cmd/probe/main.go "$out/"
for dir in network regional outbox radar; do
 mkdir -p "$out/internal/$dir"
 for file in internal/"$dir"/*.go; do
  case "$file" in *_test.go) continue;; esac
  cp "$file" "$out/internal/$dir/"
 done
done
printf '{"framework":"go","regions":["%s"]}\n' "$1" > "$out/vercel.json"
(cd "$out" && go build -buildvcs=false -o /dev/null .)
echo "$out"
