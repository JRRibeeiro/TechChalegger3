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

Se o otel-gateway reclamar de autenticação ao exportar para o New Relic, a
license key no `tfvars` está errada ou é do tipo errado (tem que ser
INGEST - LICENSE).

## 2. Métricas (o ponto a conferir primeiro)

O dashboard e o alerta dependem da métrica `calls_total`, gerada pelo connector
spanmetrics do OTel, com os rótulos `service_name` e `http_response_status_code`.
Confirme que ela existe com esses nomes. No Grafana: **Explore > fonte
Prometheus**, rode:

```promql
sum by (service_name, http_response_status_code) (rate(calls_total[5m]))
```

Esperado: linhas com `service_name="auth-service"`, `"evaluation-service"`, etc.

- Se aparecer, está tudo certo: o dashboard e o alerta vão funcionar sem tocar
  em nada.
- Se vier vazio, descubra o nome real (o OTel pode ter exportado sem o sufixo):
  no Explore, comece a digitar `calls` e veja o autocomplete; cheque também se o
  rótulo é `service_name` mesmo (menu de label do Explore). Se o nome do rótulo
  vier diferente (por exemplo sem a promoção para label), ajuste em dois lugares:
  o painel do dashboard e a query do alerta
  (`platform/grafana-extras/alerting-configmap.yaml`, a linha do `expr`).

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

## 5. APM e trace distribuído (New Relic)

New Relic > **APM & Services**: os 5 serviços aparecem. Abra o
evaluation-service > **Service map** (mapa de dependências) e
**Distributed tracing** (abra um trace do /evaluate). Prints obrigatórios.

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
| New Relic sem dados | license key errada no tfvars | logs do otel-gateway |
| Alerta não dispara | métrica 5xx não bate a query | Explore + `expr` do alerting-configmap |
| PagerDuty/Discord mudos | chave trocada | tfvars e secrets |
| Self-healer não reinicia | token ou RBAC | logs do self-healer; `kubectl auth can-i` |
