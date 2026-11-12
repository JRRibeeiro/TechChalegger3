# Fase 4: gera o go.sum dos dois serviços Go depois da instrumentação com
# OpenTelemetry. Rode UMA vez, antes do primeiro push desta fase.
#
# Precisa do Docker Desktop aberto. Na raiz do repositório:
#   powershell -ExecutionPolicy Bypass -File .\scripts\go-mod-tidy.ps1
$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "..")

foreach ($svc in @("auth-service", "evaluation-service")) {
    Write-Host "== services/$svc" -ForegroundColor Cyan
    $dir = (Resolve-Path "services\$svc").Path
    docker run --rm -v "${dir}:/app" -w /app golang:1.24-alpine go mod tidy
    if ($LASTEXITCODE -ne 0) { throw "go mod tidy falhou em $svc" }
}

Write-Host ""
Write-Host "Arquivos atualizados (devem aparecer go.mod e go.sum dos dois servicos):" -ForegroundColor Green
git status --short services/auth-service services/evaluation-service
