#!/bin/sh
set -e

DB="${DB_PATH:-/data/detur.db}"
if [ ! -f "$DB" ]; then
  litestream restore -config /etc/litestream.yml -if-replica-exists "$DB"
fi

exec litestream replicate -config /etc/litestream.yml -exec "/app/detur -portal-addr=0.0.0.0:8081"
