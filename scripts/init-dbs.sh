#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

NS=techchallenger

aplica () {
  local secret="$1" sqlfile="$2"
  echo "== $secret"
  local url
  url=$(kubectl -n "$NS" get secret "$secret" -o jsonpath='{.data.DATABASE_URL}' | base64 -d)
  kubectl -n "$NS" run "psql-init-$RANDOM" --rm -i --restart=Never \
    --image=postgres:15-alpine --env="PGURL=$url" -- \
    sh -c 'psql "$PGURL" -v ON_ERROR_STOP=1' < "$sqlfile"
}

aplica auth-service-secret      services/auth-service/db/init.sql
aplica flag-service-secret      services/flag-service/db/init.sql
aplica targeting-service-secret services/targeting-service/db/init.sql

echo
echo "Schema criado nos 3 bancos. (DynamoDB e SQS nao precisam de schema.)"
