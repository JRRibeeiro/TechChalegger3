# Relatório de Entrega - Fase 4

Tech Challenge - Observabilidade e Resposta Ativa sobre o ToggleMaster.

---

## 1. Identificação

| Campo | Valor |
|---|---|
| Nome | Jean Roberto Evaristo Ribeiro |
| RM | 368425 |
| Discord | robertoribeiroo |
| GitHub | JRRibeeiro |

Projeto individual.

---

## 2. Links

| Recurso | Link |
|---|---|
| Repositório de código e IaC | <https://github.com/JRRibeeiro/TechChalegger3> |
| Repositório de GitOps | <https://github.com/JRRibeeiro/TechChalegger3-gitops> |
| Vídeo de demonstração | <https://youtu.be/CUWHxNbKLSI> |

---

## 3. Evidências visuais

### 3.1 Dashboard do Grafana

Dashboard customizado com a saúde do ecossistema (taxa de erro 5xx do auth, pods
no ar, requisições por segundo e volume de logs), as métricas RED de cada
microsserviço, o uso de CPU e memória por pod e os logs em tempo real.

![Dashboard em operação normal: auth-service com 0% de erro, 7 pods no ar, cerca de 32 req/s e 13 logs/s chegando no Loki](evidencias/01_grafana-dashboard-saudavel.png)

*Operação normal: 0% de erro no auth-service, 7 pods no ar, ~32 req/s e ~13 logs/s no Loki.*

![Dashboard durante o incidente: taxa de erro do auth em 56,4% e erros aparecendo também no evaluation e no flag-service](evidencias/02_grafana-dashboard-durante-incidente.png)

*Durante o incidente: o erro do auth-service sobe para 56,4% e a falha aparece em
cascata no evaluation e no flag-service, que dependem dele para validar a chave.*

![Logs no Loki durante o incidente, com trace_id e span_id em cada linha](evidencias/03_grafana-logs-loki-falha-em-cascata.png)

*Logs centralizados no Loki durante o incidente. Cada linha traz o `trace_id` e o
`span_id`, o que liga o log ao trace no APM: a falha injetada no auth (HTTP 500 em
`/validate`) e o 503 propagado ao flag, ao targeting e ao evaluation.*

### 3.2 Trace distribuído no APM (Datadog)

![Trace distribuído do evaluation-service com 10 spans passando por targeting, flag e auth](evidencias/04_datadog-trace-distribuido-cadeia-completa.png)

*Trace distribuído de uma requisição ao evaluation-service: ela chama o
targeting-service e o flag-service, e cada um valida a chave no auth-service
(10 spans). Capturado durante o incidente, mostra exatamente onde o erro nasce (no
auth) e como ele se propaga até o 502 devolvido pelo evaluation.*

![Trace do evaluation-service com o span de Redis e o span de publicação na fila SQS](evidencias/05_datadog-trace-evaluation-fila-sqs.png)

*Trace em operação normal: consulta ao Redis e publicação do evento na fila SQS
(span producer `togglemaster-evaluation-events send`, `messaging.system =
aws_sqs`), que o analytics-service consome e grava no DynamoDB.*

### 3.3 Notificação de incidente no ChatOps (Discord)

![Discord: alerta do Grafana com 39,6% de erro e mensagem do self-healer com o rollout executado e concluído](evidencias/08_discord-alerta-e-self-healing.png)

*Às 19:40 o alerta chega no canal com o valor medido (39,6%, limite de 5%). No
mesmo minuto, o self-healer publica o que fez: o comando executado, o deployment,
o namespace, o valor que disparou o alerta e a confirmação de que o rollout
concluiu com 1/1 pod novo e pronto em 15 segundos.*

![Histórico do canal com um incidente anterior e a mensagem de resolução](evidencias/10_discord-historico-incidentes.png)

*Histórico do canal: um ciclo anterior completo (alerta e autocorreção às 19:10,
normalização às 19:16).*

### 3.4 Execução da automação de self-healing

![Log do self-healer: webhook recebido, runbook iniciado e executado, rollout concluído e alerta resolvido](evidencias/09_self-healer-log-runbook.png)

*Log do self-healer em dois incidentes seguidos: recebe o webhook do Grafana
(`status=firing`), inicia e executa o runbook (`kubectl rollout restart
deployment/auth-service`), confirma o rollout concluído em 12 a 15 segundos e,
minutos depois, recebe o `status=resolved`.*

### 3.5 Evidências complementares

![Regra de alerta provisionada no Grafana na pasta ToggleMaster](evidencias/06_grafana-regra-de-alerta.png)

*Regra `auth-service: taxa de erro 5xx acima de 5%`, provisionada como código
(etiqueta "Provisioned") e avaliada a cada 30 segundos. A captura mostra a regra
em Pending, logo após a injeção da falha, antes de completar o minuto que a leva
a Firing.*

![PagerDuty com o incidente aberto automaticamente para o serviço togglemaster](evidencias/07_pagerduty-incidente-aberto.png)

*Incidente aberto automaticamente no PagerDuty pelo alerta do Grafana (Events API
v2), com urgência alta, atribuído ao plantão do serviço togglemaster.*

---

## 4. Justificativa técnica

### 4.1 Arquitetura do OpenTelemetry

![Arquitetura da Fase 4](../arquitetura-fase4.png)

A telemetria é centralizada no OTel Collector, em dois papéis:

- **Gateway (Deployment)**: é a peça central. Recebe por OTLP os traces e as
  métricas dos cinco microsserviços e os logs vindos do agente. A partir dos
  traces, gera as métricas RED (taxa, erros e duração) pelo connector
  spanmetrics. Em seguida roteia cada sinal para o destino certo: traces e
  métricas para o Datadog, métricas também para o Prometheus (via receptor
  OTLP), e logs para o Loki e para o Datadog.
- **Agente (DaemonSet)**: roda um pod por nó, lê os logs de todos os contêineres
  do nó (receptor filelog), enriquece com os metadados do Kubernetes e envia ao
  gateway.

A instrumentação dos serviços seguiu a linguagem de cada um. Nos serviços em Go
(auth e evaluation) foi usado o SDK do OpenTelemetry com o middleware HTTP, mais
spans manuais para Redis, PostgreSQL e a fila SQS. A propagação de contexto (o
cabeçalho traceparent nas chamadas HTTP e os atributos na mensagem da fila)
costura o trace distribuído de ponta a ponta, inclusive atravessando a fila até
o analytics. Nos serviços em Python (flag, targeting e analytics) foi usada a
instrumentação automática (`opentelemetry-instrument`), que cobre Flask, as
chamadas HTTP, o PostgreSQL e o boto3; no analytics, a continuação do trace a
partir da mensagem da fila foi feita manualmente.

A decisão de centralizar tudo no Collector tem um efeito prático importante:
trocar o APM ou acrescentar um backend novo é mudança de configuração do gateway,
não alteração do código dos serviços.

### 4.2 Datadog em vez de New Relic

Foram as duas opções do enunciado. A escolha pelo Datadog apoiou-se em dois
pontos. O primeiro é a relevância de mercado: o Datadog é hoje uma das
plataformas de observabilidade mais adotadas pela indústria, então a experiência
prática com APM, Service Map e traces distribuídos tem valor direto no mundo
real, além do acadêmico. O segundo é a integração nativa: o Datadog recebe
OpenTelemetry por OTLP através do exporter oficial do Collector, então o gateway
exporta direto para ele, sem agente proprietário no caminho dos serviços --
mantendo a arquitetura fiel ao requisito de ter o OTel como peça central.

A contrapartida honesta é o custo: o APM do Datadog é gratuito apenas durante o
trial (14 dias), enquanto o New Relic oferece 100 GB por mês de forma permanente.
Essa limitação não compromete a arquitetura: como todo o roteamento está
centralizado no Collector (seção 4.1), trocar o backend de APM é uma mudança de
configuração do gateway, não do código dos serviços -- e essa própria facilidade
de troca é uma evidência prática do desenho adotado.

### 4.3 PagerDuty em vez de OpsGenie

Também foram as duas opções do enunciado. A escolha pelo PagerDuty foi, antes de
tudo, de disponibilidade: a Atlassian encerrou a venda do OpsGenie para novos
clientes em junho de 2025 e programou o fim do serviço para 2027, ou seja, não é
mais possível criar uma conta nova. O PagerDuty segue com um plano gratuito para
até cinco usuários e com a Events API v2, que é o que o alerta do Grafana usa
para abrir o incidente automaticamente.

### 4.4 Alerta inteligente e self-healing

O alerta configurado dispara quando a taxa de erros HTTP 5xx do auth-service
passa de 5% por um minuto, exatamente o exemplo do enunciado. Ele segue por uma
política de notificação que o encaminha para três destinos: abre o incidente no
PagerDuty, avisa no Discord e, por carregar o rótulo
`self_healing=rollout-restart`, aciona o self-healer.

O self-healer é a automação de resposta (Runbook Automation). Ele recebe o
webhook do Grafana e executa o equivalente a
`kubectl rollout restart deployment/auth-service`, que é a ação corretiva
sugerida no enunciado. Para não transformar a automação em um novo risco, ele tem
proteções: exige um token no webhook, só aceita reiniciar os cinco deployments do
projeto (allowlist), respeita um intervalo mínimo entre reinícios do mesmo
serviço (cooldown) e roda com permissão mínima no cluster, podendo apenas
consultar e reiniciar esses deployments.

Para a demonstração, o auth-service tem um modo de falha controlada (chaos) que
faz o `/validate` responder HTTP 500. Esse estado vive só na memória do pod, então
o próprio rollout restart executado pelo self-healer devolve o serviço ao normal,
o que fecha o ciclo detecção, notificação e correção sem intervenção humana.

---

## 5. Onde está cada coisa no repositório

| Requisito | Local |
|---|---|
| IaC com a camada de observabilidade | `terraform/observability.tf` |
| Stack de monitoramento (Helm no GitOps) | `TechChalegger3-gitops/platform/` e `argocd/observability.yaml` |
| OTel Collector (gateway e agente) | `TechChalegger3-gitops/platform/otel-gateway`, `platform/otel-agent` |
| Instrumentação dos serviços | `services/*/` (Go: `telemetry.go`; Python: Dockerfile com `opentelemetry-instrument`) |
| Dashboard do Grafana | `TechChalegger3-gitops/platform/grafana-extras/dashboard-configmap.yaml` |
| Alerta, contact points e política | `TechChalegger3-gitops/platform/grafana-extras/alerting-configmap.yaml` |
| Self-healing | `services/self-healer/` e `TechChalegger3-gitops/platform/self-healer/` |
| Falha controlada e dados iniciais | `scripts/chaos-on-job.yaml`, `scripts/chaos-off-job.yaml`, `scripts/db-init-job.yaml` |
| Diagrama de arquitetura | `docs/arquitetura-fase4.drawio` e `docs/arquitetura-fase4.png` |
| Guia de execução e checklist | `docs/fase4/GUIA-FASE4.md`, `docs/fase4/CHECKLIST-VALIDACAO.md` |
