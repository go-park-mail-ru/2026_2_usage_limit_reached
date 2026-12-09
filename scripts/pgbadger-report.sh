#!/bin/sh
set -eu

command -v pgbadger >/dev/null || { echo 'Install pgBadger first (see README).' >&2; exit 1; }
mkdir -p reports
logs=$(mktemp -d "${TMPDIR:-/tmp}/hwdb3-pglogs.XXXXXXXX")
trap 'rm -rf "$logs"' EXIT HUP INT TERM
docker compose cp db:/var/lib/postgresql/data/log/. "$logs/"
pgbadger --prefix '%t [%p]: [%l-1] user=%u,db=%d,app=%a,client=%h ' \
  --outfile reports/pgbadger.html "$logs"/*.log
echo 'Report: reports/pgbadger.html'
