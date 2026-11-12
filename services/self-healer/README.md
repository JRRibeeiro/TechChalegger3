# self-healer (Python)

Runbook Automation do ToggleMaster, criado na Fase 4.

Quando uma regra de alerta do Grafana com o rótulo `self_healing=rollout-restart`
entra em **Firing**, o Grafana chama este serviço por webhook e ele executa o
runbook equivalente a:

```bash
kubectl rollout restart deployment/<deployment do alerta> -n techchallenger
```

Depois ele acompanha o rollout até os pods novos ficarem prontos, avisa no
Discord e registra a ação como *change event* no PagerDuty.

## Proteções

| Proteção | Para quê |
|---|---|
| Token no header `Authorization` | só o Grafana consegue acionar |
| Allowlist (`ALLOWED_DEPLOYMENTS`) | só os 5 serviços do ToggleMaster |
| Cooldown (`COOLDOWN_SECONDS`, padrão 300) | evita loop de restart se a causa não for resolvida por restart |
| RBAC mínimo | o ServiceAccount só pode `get` e `patch` nos 5 deployments |
| `DRY_RUN=true` | registra o que faria, sem executar |

## Variáveis

| Variável | Origem |
|---|---|
| `SELF_HEALER_TOKEN` | Secret `self-healer` (Terraform) |
| `DISCORD_WEBHOOK_URL` | Secret `self-healer` (Terraform) |
| `PAGERDUTY_ROUTING_KEY` | Secret `self-healer` (Terraform) |
| `TARGET_NAMESPACE`, `ALLOWED_DEPLOYMENTS`, `COOLDOWN_SECONDS` | Deployment (GitOps) |

## Teste manual

```bash
kubectl -n monitoring port-forward svc/self-healer 8080:8080
TOKEN=$(kubectl -n monitoring get secret self-healer -o jsonpath='{.data.SELF_HEALER_TOKEN}' | base64 -d)
curl -s -X POST localhost:8080/webhook -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"firing","alerts":[{"status":"firing","labels":{"alertname":"teste-manual","deployment":"auth-service","self_healing":"rollout-restart"},"valueString":"teste"}]}'
```
