#!/usr/bin/env bash
# Fase 4: gera o go.sum dos dois serviços Go depois da instrumentação com
# OpenTelemetry. Rode UMA vez, antes do primeiro push desta fase.
#
# Usa o Go instalado, se existir; senão usa um container golang (Docker).
#   bash scripts/go-mod-tidy.sh
set -euo pipefail
cd "$(dirname "$0")/.."

for svc in auth-service evaluation-service; do
  echo "== services/$svc"
  if command -v go >/dev/null 2>&1; then
    (cd "services/$svc" && go mod tidy)
  else
    docker run --rm -v "$PWD/services/$svc:/app" -w /app golang:1.24-alpine go mod tidy
  fi
done

echo
echo "Arquivos atualizados (devem aparecer go.mod e go.sum dos dois serviços):"
git status --short services/auth-service services/evaluation-service
