#!/bin/sh
set -eu

script="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)/safe-blue-green-cutover.sh"
test -f "$script" || { echo "missing $script" >&2; exit 1; }
command -v bash >/dev/null 2>&1 || exit 0
bash -n "$script"
status=0
output=$(bash "$script" 2>&1) || status=$?
test "$status" = 64
printf '%s' "$output" | grep -Fq 'deploy/release.py'
if grep -E 'docker (stop|rm|compose)|caddy reload' "$script"; then
  echo 'retired deployment command must never change the live environment' >&2
  exit 1
fi
echo 'legacy release path is blocked'
