# Checklist de validação rápida - Fase 4

Rode isto depois do `kubectl apply -f argocd/` e antes de gravar o vídeo. Serve
para confirmar que cada evidência obrigatória está operando e para pegar cedo o
único ponto que pode variar de ambiente para ambiente (o nome exato de um rótulo
de métrica ou de log).

## 1. Tudo de pé

```bash
kubectl get applications -n argocd          # todos Synced/Healthy
kubectl get pods -n monitoring              # prometheus, grafana, loki, otel-gateway, otel-agent, self-healer
kubectl get pods -n techchallenger          # 5 serviços + loadgen Running
kubectl logs -n monitoring -l app=otel-gateway --tail=20   # sem erro de export
```

Se o otel-gateway reclamar de autenticação (403) ao exportar para o Datadog, a
`datadog_api_key` no `tfvars` está errada (tem que ser API Key, não Application
Key) ou o `datadog_site` não bate com a conta.

## 2. Métricas (o ponto a conferir primeiro)

O dashboard e o alerta dependem da métrica `traces_span_metrics_calls_total`,
gerada pelo connector spanmetrics do OTel, com os rótulos `service_name` e
`status_code` (erro = `STATUS_CODE_ERROR`). No Grafana: **Explore > fonte
Prometheus**, rode:

```promql
sum by (service_name, status_code) (rate(traces_span_metrics_calls_total[5m]))
```

Esperado: linhas para os 5 serviços, com o auth-service em `STATUS_CODE_OK`
quando não há caos.

- Se o auth e o evaluation não aparecerem, não há tráfego de negócio: confira o
  controlador de Ingress e os logs do loadgen (`eval=200 auth=200`).
- O spanmetrics não expõe o código HTTP, só o status do span. Por isso o
  baseline do auth precisa ser saudável: o loadgen usa uma chave válida, porque
  um 401 também contaria como erro.

## 3. Logs no Loki

No Grafana: **Explore > fonte Loki**:

```logql
{service_name="auth-service"}
```

Esperado: linhas de log em tempo real. Se vier vazio, confira o rótulo que o
Loki promoveu (no Explore, botão de labels) e ajuste o painel de logs do
dashboard se o nome do rótulo for outro.

## 4. Dashboard

Grafana > Dashboards > **ToggleMaster - Observabilidade (Fase 4)**. Com o
loadgen rodando, os painéis de requisições, recursos e logs devem se mover.
Este é o print obrigatório do relatório.

## 5. APM e trace distribuído (Datadog)

Datadog > **APM > Services**: os 5 serviços aparecem. Em **APM > Service Map**,
clique no evaluation-service (mapa de dependências); em **APM > Traces**, abra
um trace do /evaluate com vários spans. Prints obrigatórios.

## 6. Incidente e self-healing (ensaio)

```bash
MK=$(kubectl -n techchallenger get secret auth-service-secret -o jsonpath='{.data.MASTER_KEY}' | base64 -d)
LB=$(kubectl -n ingress-nginx get svc ingress-nginx-controller -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')
curl -s -X POST "http://$LB/auth/admin/chaos" -H "Authorization: Bearer $MK" -H 'Content-Type: application/json' -d '{"error_rate": 1.0}'
```

Em 1 a 2 minutos, confira, nesta ordem:

- [ ] taxa de erro 5xx do auth sobe no dashboard
- [ ] alerta em **Firing** (Grafana > Alerting)
- [ ] incidente aberto no **PagerDuty**
- [ ] notificação no **Discord**
- [ ] self-healer executando: `kubectl -n monitoring logs -l app=self-healer -f`
- [ ] pods do auth reiniciando: `kubectl -n techchallenger get pods -l app=auth-service -w`
- [ ] taxa de erro volta ao normal depois do restart

Se o PagerDuty ou o Discord não receberem, é quase sempre chave trocada: confira
`PAGERDUTY_ROUTING_KEY` (Events API v2) e `DISCORD_WEBHOOK_URL` no `tfvars`, e
que o secret foi recriado (`terraform apply`).

Para repetir, lembre do cooldown de 5 minutos por serviço no self-healer.

## Mini-guia de "não apareceu"

| Sintoma | Causa provável | Onde olhar |
|---|---|---|
| Métrica `calls_total` vazia | spanmetrics sem tráfego, ou nome de rótulo diferente | loadgen de pé; Explore do Prometheus |
| Logs vazios no Loki | rótulo promovido com outro nome | Explore do Loki, botão de labels |
| Datadog sem dados | API key ou site errados no tfvars (403) | logs do otel-gateway |
| Alerta não dispara | métrica 5xx não bate a query | Explore + `expr` do alerting-configmap |
| PagerDuty/Discord mudos | chave trocada | tfvars e secrets |
| Self-healer não reinicia | token ou RBAC | logs do self-healer; `kubectl auth can-i` |
