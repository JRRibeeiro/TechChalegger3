# Relatório de Entrega - Fase 4

Tech Challenge - Observabilidade e Resposta Ativa sobre o ToggleMaster.

> Preencha os campos entre colchetes e insira os prints nos lugares indicados.
> Depois exporte este documento para PDF (instruções no fim).

---

## 1. Identificação

| Campo | Valor |
|---|---|
| Nome | Jean Roberto Evaristo Ribeiro (Roberto) |
| RM | [SEU RM] |
| Username | JRRibeeiro |

> Projeto feito individualmente. Se houver mais integrantes, acrescente as
> linhas correspondentes (nome, RM e username de cada um).

---

## 2. Links

| Recurso | Link |
|---|---|
| Repositório de código | <https://github.com/JRRibeeiro/TechChalegger3> |
| Repositório de GitOps | <https://github.com/JRRibeeiro/TechChalegger3-gitops> |
| Vídeo de demonstração | [COLE O LINK DO VÍDEO] |

---

## 3. Evidências visuais (obrigatório)

### 3.1 Dashboard do Grafana

Dashboard customizado com saúde do ecossistema: uso de recursos do cluster,
taxa de requisições dos microsserviços e painel de logs em tempo real.

> [INSIRA AQUI O PRINT DO DASHBOARD DO GRAFANA]

### 3.2 Trace distribuído no APM (Datadog)

Trace de uma requisição ao evaluation-service, mostrando o caminho completo
pela cadeia de serviços.

> [INSIRA AQUI O PRINT DE UM TRACE DISTRIBUÍDO NO DATADOG]

### 3.3 Notificação de incidente no ChatOps (Discord)

Notificação detalhada do alerta chegando no canal do Discord.

> [INSIRA AQUI O PRINT DA NOTIFICAÇÃO NO DISCORD]

### 3.4 Execução da automação de self-healing

Log do self-healer executando o rollout restart, ou o terminal mostrando os
pods do auth-service reiniciando automaticamente.

> [INSIRA AQUI O PRINT DO LOG / EXECUÇÃO DO SELF-HEALER]

Prints complementares recomendados (somam pontos, pois reforçam o "mostrar
operando"): o alerta em Firing no Grafana, o incidente aberto no PagerDuty e o
Service map no Datadog.

---

## 4. Justificativa técnica

### 4.1 Arquitetura do OpenTelemetry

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
passa de 5%, exatamente o exemplo do enunciado. Ele segue por uma política de
notificação que o encaminha para três destinos: abre o incidente no PagerDuty,
avisa no Discord e, por carregar o rótulo `self_healing=rollout-restart`, aciona
o self-healer.

O self-healer é a automação de resposta (Runbook Automation). Ele recebe o
webhook do Grafana e executa o equivalente a
`kubectl rollout restart deployment/auth-service`, que é a ação corretiva
sugerida no enunciado. Para não transformar a automação em um novo risco, ele tem
proteções: exige um token no webhook, só aceita reiniciar os cinco deployments do
projeto (allowlist), respeita um intervalo mínimo entre reinícios do mesmo
serviço (cooldown) e roda com permissão mínima no cluster, podendo apenas
consultar e reiniciar esses deployments.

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

---

## Como exportar para PDF

Com o Pandoc instalado:

```bash
pandoc docs/fase4/RELATORIO-FASE4.md -o RELATORIO-FASE4.pdf
```

Ou abra o arquivo no VS Code com a extensão Markdown PDF, ou cole o conteúdo no
Google Docs e baixe como PDF. Confira se os prints apareceram antes de gerar o
arquivo final.
