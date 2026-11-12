# Roteiro do vídeo - Fase 4 (até 25 minutos)

Objetivo: evidenciar cada requisito funcionando na prática. A regra de avaliação
é clara: o que não for mostrado operando perde ponto. O roteiro abaixo cobre, em
ordem, tudo o que o enunciado pede para o vídeo.

Antes de gravar, deixe pronto:

- O gerador de tráfego rodando (`kubectl -n techchallenger get deploy loadgen`).
- O Grafana aberto no dashboard da Fase 4.
- O New Relic aberto na tela de APM.
- O PagerDuty e o canal do Discord abertos.
- Três terminais prontos: um para o chaos, um para os logs do self-healer, um
  para assistir os pods do auth reiniciando.

Tempo total alvo: cerca de 22 minutos, com folga para a margem de 25.

---

## Bloco 1. Abertura e contexto (0:00 a 2:00)

- Diga o nome do projeto e o que a Fase 4 acrescenta: observabilidade total e
  resposta ativa sobre a arquitetura automatizada das fases anteriores.
- Mostre em uma frase a jornada: Fase 2 subiu os 5 microsserviços, Fase 3
  automatizou (Terraform, CI/CD com DevSecOps, GitOps), Fase 4 instrumenta e
  monitora.
- Resuma o que será demonstrado: métricas, logs, traces, alerta, incidente e
  autocorreção.

## Bloco 2. Visão geral: o que já roda (2:00 a 4:30)

- Terminal: `kubectl get nodes` e `kubectl get pods -n techchallenger`. Mostre os
  5 serviços e o gerador de tráfego de pé.
- Terminal: `kubectl get applications -n argocd`. Mostre tudo `Synced` e
  `Healthy`, incluindo os Applications novos da observabilidade (kube-prometheus-
  stack, loki, otel-gateway, otel-agent, self-healer, grafana-extras).
- Fale a mensagem central: o cluster continua vindo de IaC (Terraform) e a
  entrega continua por GitOps (ArgoCD). A stack de monitoramento entrou pelo
  mesmo caminho, como Helm chart versionado no repositório de GitOps.

## Bloco 3. Métricas, logs e o papel do OTel (4:30 a 9:30)

- Abra o Grafana no dashboard **ToggleMaster - Observabilidade (Fase 4)**.
- Painéis do topo: taxa de erro do auth, pods no ar, requisições por segundo,
  logs por segundo. Mostre os números se movendo por causa do gerador de tráfego.
- Painéis RED: taxa de requisições por serviço e taxa de erro por serviço.
  Explique que vêm das métricas que o OTel gera a partir dos traces (spanmetrics).
- Painéis de recursos: CPU e memória por pod do namespace.
- Painel de logs ao vivo: mostre os logs dos microsserviços chegando em tempo
  real. Explique que são os logs de todos os pods, coletados pelo agente do OTel
  e centralizados no Loki.
- Explique a arquitetura do OTel em uma frase apoiada no diagrama do guia: os
  serviços e o agente mandam tudo para o Collector gateway, e ele roteia métricas
  para o Prometheus, logs para o Loki e os três sinais para o New Relic.

## Bloco 4. APM e trace distribuído (9:30 a 14:00)

- Abra o New Relic em APM & Services. Mostre os 5 serviços aparecendo.
- Abra o **Service map** a partir do evaluation-service. Mostre o mapa de
  dependências ligando evaluation a flag, targeting, auth, e ao analytics pela
  fila. Comente que esse desenho é montado sozinho a partir dos traces.
- Faça uma requisição de teste ao `/evaluate` (pode ser pelo navegador ou por
  curl) e abra o trace distribuído correspondente. Percorra o caminho da
  requisição: a entrada no evaluation, as chamadas ao flag e ao targeting, a
  validação no auth, o acesso ao Redis e a publicação na fila. Destaque que o
  trace atravessa até a fila SQS e continua no analytics.

## Bloco 5. O incidente, do erro à autocorreção (14:00 a 21:00)

Esta é a prova real. Narre cada passo enquanto acontece.

- Terminal 1: ligue o chaos no auth-service.
  `curl -X POST http://$LB/auth/admin/chaos ... -d '{"error_rate": 1.0}'`
  Explique que está injetando falha de propósito, simulando o serviço quebrando.
- Grafana: mostre a taxa de erro 5xx do auth subindo no painel.
- Grafana (Alerting): mostre a regra **auth-service: taxa de erro 5xx acima de
  5%** passando para **Firing**.
- PagerDuty: mostre o incidente aberto automaticamente.
- Discord: mostre a notificação detalhada chegando no canal.
- Terminal 2: `kubectl -n monitoring logs -l app=self-healer -f`. Mostre o
  self-healer recebendo o webhook e executando o runbook (o rollout restart).
- Terminal 3: `kubectl -n techchallenger get pods -l app=auth-service -w`.
  Mostre os pods do auth sendo recriados sozinhos.
- Volte ao Grafana: mostre a taxa de erro voltando ao normal depois do reinício.
- Discord: mostre a mensagem do self-healer avisando que o rollout terminou.
- Explique por que funciona: o estado do chaos vivia só na memória do pod antigo,
  então os pods novos nascem limpos, sem intervenção humana.

## Bloco 6. Fechamento (21:00 a 22:00)

- Recapitule o que foi mostrado funcionando: métricas e logs no Grafana, OTel
  roteando, trace distribuído e service map no New Relic, alerta inteligente,
  incidente no PagerDuty, ChatOps no Discord e autocorreção pelo self-healer.
- Cite onde está cada coisa no repositório (IaC, GitOps, instrumentação e o
  script de self-healing) e encerre.

---

Dicas de captura, pensando nas evidências obrigatórias do relatório. Durante o
Bloco 3, 4 e 5, tire os prints exigidos: o dashboard do Grafana, um trace
distribuído no New Relic, a notificação no Discord e o log da execução do
self-healer. Assim o relatório fica completo sem precisar regravar nada.
