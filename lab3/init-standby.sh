#!/bin/bash
set -e

until pg_isready -h postgres-primary -p 5432 -U postgres; do
  echo "Waiting for primary..."
  sleep 2
done

if [ ! -f "$PGDATA/PG_VERSION" ]; then
  echo "Taking base backup from primary..."
  rm -rf "$PGDATA"/*
  
  export PGPASSWORD=replicapass
  pg_basebackup -h postgres-primary -p 5432 -U replicator -D "$PGDATA" -Fp -Xs -R -P -v
  echo "hot_standby = on" >> "$PGDATA/postgresql.auto.conf"
  chown -R postgres:postgres "$PGDATA"
  chmod 0700 "$PGDATA"
  
  
fi

echo "Starting standby server..."
exec su postgres -c "postgres -D '$PGDATA' -c hot_standby=on"