# Relatório de Entrega - Fase 4

Tech Challenge: Observabilidade e Resposta Ativa sobre o ToggleMaster.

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

## 3. Contexto e objetivo

Na Fase 3 o ToggleMaster passou a nascer inteiro como código: a infraestrutura em Terraform, o pipeline com DevSecOps e a entrega por GitOps com o ArgoCD. O ambiente subia e se mantinha sozinho, mas havia um ponto cego. Se um dos cinco microsserviços começasse a falhar, eu não tinha como saber onde, por que, nem desde quando. A descoberta dependeria de alguém reclamar.

A Fase 4 foi resolver isso em duas frentes. A primeira é enxergar o sistema por dentro: métricas, logs e traces dos cinco serviços, centralizados e correlacionados. A segunda é fazer o sistema reagir sozinho quando algo quebra: detectar a falha, avisar quem precisa saber e executar a correção sem esperar uma pessoa.

Os cinco microsserviços continuam os mesmos das fases anteriores, sem mudança de contrato:

- **auth-service (Go)**: emite e valida as chaves de API
- **flag-service (Python/Flask)**: cadastro das flags
- **targeting-service (Python/Flask)**: regras de segmentação
- **evaluation-service (Go)**: avalia a flag para cada usuário, usa cache no Redis e publica o evento na fila SQS
- **analytics-service (Python)**: consome a fila e grava no DynamoDB

Toda a camada nova entrou pelo mesmo caminho do resto da plataforma: Helm charts e manifestos versionados no repositório de GitOps, sincronizados pelo ArgoCD, sobre o cluster EKS criado pelo Terraform.

---

## 4. Evidências

### 4.1 Dashboard do Grafana

Montei um dashboard próprio para a Fase 4 com quatro blocos: a saúde geral (taxa de erro do auth, pods no ar, requisições por segundo e volume de logs), as métricas RED de cada serviço, o consumo de CPU e memória por pod e os logs em tempo real.

![Dashboard em operação normal](evidencias/01_grafana-dashboard-saudavel.png)

*Operação normal: 0% de erro no auth-service, 7 pods no ar, cerca de 32 requisições por segundo e 13 linhas de log por segundo chegando no Loki.*

![Dashboard durante o incidente](evidencias/02_grafana-dashboard-durante-incidente.png)

*Durante o incidente: o erro do auth-service chega a 56,4%. No painel de erro por serviço dá para ver a falha se espalhando para o evaluation e o flag-service, que dependem do auth para validar a chave.*

![Logs no Loki durante o incidente](evidencias/03_grafana-logs-loki-falha-em-cascata.png)

*Logs do mesmo momento, centralizados no Loki. Cada linha carrega o trace_id e o span_id, então dá para sair do log e chegar no trace exato daquela requisição. Aqui aparecem a falha injetada no auth (HTTP 500 no /validate) e o 503 que ela provoca no flag, no targeting e no evaluation.*

### 4.2 Trace distribuído no APM (Datadog)

![Trace distribuído durante o incidente](evidencias/04_datadog-trace-distribuido-cadeia-completa.png)

*Uma requisição ao evaluation-service com 10 spans. Ele chama o targeting e o flag, e cada um valida a chave no auth. Como foi capturado durante o incidente, o trace mostra exatamente onde o erro nasce (no auth) e o caminho que ele faz até virar um 502 na resposta do evaluation.*

![Trace com publicação na fila SQS](evidencias/05_datadog-trace-evaluation-fila-sqs.png)

*Uma requisição em operação normal, com a consulta ao Redis e a publicação do evento na fila SQS (span producer togglemaster-evaluation-events send, messaging.system = aws_sqs). O analytics consome essa fila e grava no DynamoDB.*

### 4.3 Notificação no ChatOps (Discord)

![Alerta e self-healing no Discord](evidencias/08_discord-alerta-e-self-healing.png)

*Às 19:40 o alerta chega no canal com o valor medido (39,6%, contra um limite de 5%). No mesmo minuto o self-healer publica o que fez: o comando executado, o deployment, o namespace, o valor que disparou o alerta e a confirmação de que o pod novo ficou pronto em 15 segundos.*

![Histórico do canal](evidencias/10_discord-historico-incidentes.png)

*Histórico do canal com um ciclo anterior completo: alerta e correção às 19:10, normalização às 19:16.*

### 4.4 Execução do self-healing

![Log do self-healer](evidencias/09_self-healer-log-runbook.png)

*Log do self-healer em dois incidentes seguidos. Em cada um ele recebe o webhook do Grafana, executa o rollout restart do auth-service, confirma que o rollout terminou (entre 12 e 15 segundos) e, minutos depois, recebe o aviso de que o alerta foi resolvido.*

### 4.5 Evidências complementares

![Regra de alerta no Grafana](evidencias/06_grafana-regra-de-alerta.png)

*A regra do alerta, provisionada como código (por isso a etiqueta Provisioned) e avaliada a cada 30 segundos. O print foi tirado logo depois da falha injetada, com a regra em Pending, antes de completar o minuto que a leva para Firing.*

![Incidente no PagerDuty](evidencias/07_pagerduty-incidente-aberto.png)

*O incidente aberto automaticamente no PagerDuty pelo alerta do Grafana, com urgência alta, para o plantão do serviço togglemaster.*

---

## 5. Decisões técnicas

### 5.1 OpenTelemetry como peça central

![Arquitetura da Fase 4](../arquitetura-fase4.png)

Nenhum serviço fala direto com o Datadog, o Prometheus ou o Loki. Todos mandam a telemetria para o OTel Collector, que roda em dois papéis:

- **Gateway (Deployment)**: recebe por OTLP os traces e as métricas dos cinco serviços e os logs vindos do agente. A partir dos traces ele gera as métricas RED (taxa, erros e duração) com o connector spanmetrics, e depois entrega cada sinal no lugar certo: traces e métricas para o Datadog, métricas para o Prometheus e logs para o Loki e para o Datadog.
- **Agente (DaemonSet)**: roda um pod por nó, lê os logs de todos os contêineres, acrescenta os metadados do Kubernetes e envia para o gateway.

A instrumentação seguiu a linguagem de cada serviço. No Go (auth e evaluation) usei o SDK do OpenTelemetry com o middleware HTTP e criei spans manuais para Redis, PostgreSQL e SQS. A propagação de contexto, pelo cabeçalho traceparent nas chamadas HTTP e pelos atributos da mensagem na fila, é o que costura o trace de ponta a ponta, inclusive atravessando a fila até o analytics. No Python (flag, targeting e analytics) usei a instrumentação automática, que cobre o Flask, as chamadas HTTP, o PostgreSQL e o boto3. No analytics, a continuação do trace a partir da mensagem da fila precisou ser feita manualmente.

Esse desenho tem uma consequência prática que eu considero a mais importante da fase: trocar o APM ou acrescentar um backend novo é mudança de configuração no gateway. O código dos serviços não sabe para onde a telemetria vai.

### 5.2 Datadog em vez de New Relic

As duas opções estavam no enunciado. Escolhi o Datadog por dois motivos. O primeiro é a relevância de mercado: é uma das plataformas de observabilidade mais usadas hoje, e ter trabalhado com APM, Service Map e trace distribuído nele vale tanto aqui quanto fora da pós. O segundo é que ele recebe OpenTelemetry nativamente pelo exporter oficial do Collector, sem agente proprietário no caminho dos serviços, o que manteve o OTel como peça central como o enunciado pede.

O lado negativo é o custo. O APM do Datadog é gratuito só durante o trial de 14 dias, enquanto o New Relic oferece 100 GB por mês de forma permanente. Como todo o roteamento está no Collector, essa limitação não prende o projeto: trocar para o New Relic seria mudar a configuração do gateway, e mais nada.

### 5.3 PagerDuty em vez de OpsGenie

Aqui a decisão foi de disponibilidade. A Atlassian encerrou a venda do OpsGenie para novos clientes em junho de 2025 e marcou o fim do serviço para 2027, então não é mais possível criar uma conta nova. O PagerDuty tem plano gratuito para até cinco usuários e a Events API v2, que é o que o Grafana usa para abrir o incidente.

### 5.4 Alerta e self-healing

O alerta dispara quando a taxa de erros 5xx do auth-service passa de 5% durante um minuto, que é exatamente o exemplo do enunciado. Esse minuto de espera existe para não acionar ninguém por causa de um pico isolado. Quando dispara, a política de notificação manda o alerta para três lugares ao mesmo tempo: abre o incidente no PagerDuty, avisa no Discord e, por causa do rótulo `self_healing=rollout-restart`, chama o self-healer.

O self-healer é a automação de resposta. Ele recebe o webhook do Grafana e executa o equivalente a `kubectl rollout restart deployment/auth-service`. Como uma automação que reinicia serviços pode virar um risco, coloquei algumas travas: ele exige um token no webhook, só aceita reiniciar os cinco deployments do projeto, respeita um intervalo mínimo entre reinícios do mesmo serviço e roda com a permissão mínima no cluster, podendo apenas consultar e reiniciar esses deployments.

Para demonstrar, o auth-service tem um modo de falha controlada que faz o /validate responder HTTP 500. Esse estado vive só na memória do pod, então o próprio restart feito pelo self-healer devolve o serviço ao normal. É isso que fecha o ciclo de detecção, notificação e correção sem ninguém intervir.

---

## 6. Problemas reais encontrados e corrigidos

Boa parte do trabalho desta fase não foi instalar ferramenta, foi descobrir por que o sinal não batia com a realidade. Nenhum dos problemas abaixo aparecia como erro na tela. Tudo parecia funcionar.

### 6.1 Um alerta que nunca ia disparar

**Sintoma:** a regra do alerta ficava sempre em Normal, sem dados, mesmo com o auth respondendo erro.

**Causa raiz:** a consulta procurava a métrica `calls_total` com o rótulo `http_response_status_code`. No stack real, o spanmetrics gera a métrica com o nome `traces_span_metrics_calls_total`, e o status fica no rótulo `status_code` com o valor `STATUS_CODE_ERROR`. A consulta não encontrava nada e o Grafana interpretava a ausência de dados como normal.

**Correção:** a consulta do alerta e as onze consultas do dashboard passaram a usar o nome e o rótulo reais. Conferi no Explore do Grafana antes de confiar no painel.

### 6.2 Baseline com 100% de erro

**Sintoma:** com o alerta corrigido, o auth passou a aparecer com 100% de erro sem nenhuma falha injetada.

**Causa raiz:** o gerador de tráfego chamava o /validate com uma chave inválida de propósito. O auth respondia 401 e marcava o span como erro. O spanmetrics não expõe o código HTTP, só o status do span, então não havia como separar um 401 esperado de um 500 de verdade. Do jeito que estava, o alerta ficaria disparado o tempo todo e o self-healer reiniciaria o serviço em loop.

**Correção:** o gerador de tráfego passou a criar uma chave válida quando sobe, usando a chave mestra do secret do auth, e a usar essa chave nas chamadas. O baseline foi para 0%, e o erro só aparece quando existe falha de verdade.

### 6.3 Banco recriado sem as tabelas

**Sintoma:** depois de recriar o ambiente na conta nova do lab, toda validação do auth falhava, inclusive a criação de chaves.

**Causa raiz:** o auth só abre a conexão com o banco, ele não cria o schema. O RDS novo nasceu vazio, e o `init.sql` de cada serviço não roda sozinho.

**Correção:** criei um Job (`scripts/db-init-job.yaml`) que roda dentro do cluster, lê a conexão de cada banco direto dos secrets e cria as tabelas. Ele pode ser executado quantas vezes for preciso sem efeito colateral.

### 6.4 O trace distribuído que não existia

**Sintoma:** o Datadog só mostrava traces do auth. O evaluation, que é o começo da cadeia, não recebia tráfego, e o gerador de tráfego recebia 404 no /evaluate.

**Causa raiz:** foram dois problemas em sequência. O Ingress tem um rewrite que corta o prefixo `/evaluate` antes de repassar a requisição, então a chamada chegava no serviço como `/` e voltava 404. E, por baixo disso, a chave que o evaluation usa para chamar o flag e o targeting não estava cadastrada no auth. Se eu corrigisse só o caminho, a cadeia inteira passaria a responder 401 e o alerta dispararia sozinho.

**Correção:** o mesmo Job do item anterior passou a cadastrar a chave de serviço do evaluation e a criar uma flag de demonstração com uma regra de 50%. Só depois disso o gerador de tráfego foi corrigido para usar o caminho `/evaluate/evaluate`. A ordem importa: dados primeiro, tráfego depois. A partir daí a cadeia completa passou a aparecer no Service Map e nos traces.

### 6.5 Painel de logs sem dados

**Sintoma:** o painel "Logs/s no Loki" mostrava No data, mesmo com os logs chegando.

**Causa raiz:** a consulta era LogQL, a linguagem do Loki, mas o painel estava apontando para o datasource do Prometheus.

**Correção:** o painel passou a usar o datasource do Loki, filtrando pelos cinco serviços.

### 6.6 Datadog recusando a telemetria

**Sintoma:** o gateway do Collector registrava erro 403 ao exportar para o Datadog, e nada aparecia no APM.

**Causa raiz:** a chave de API do Datadog configurada no Terraform estava inválida.

**Correção:** chave corrigida no `terraform.tfvars`, `terraform apply` para atualizar o secret e restart do gateway. O 403 sumiu e os traces começaram a chegar.

---

## 7. Onde está cada coisa

| Requisito | Local |
|---|---|
| IaC com a camada de observabilidade | `terraform/observability.tf` |
| Stack de monitoramento (Helm no GitOps) | `TechChalegger3-gitops/platform/` e `argocd/observability.yaml` |
| OTel Collector (gateway e agente) | `TechChalegger3-gitops/platform/otel-gateway` e `platform/otel-agent` |
| Instrumentação dos serviços | `services/*/` (Go: `telemetry.go`; Python: Dockerfile com `opentelemetry-instrument`) |
| Dashboard do Grafana | `TechChalegger3-gitops/platform/grafana-extras/dashboard-configmap.yaml` |
| Alerta, contact points e política | `TechChalegger3-gitops/platform/grafana-extras/alerting-configmap.yaml` |
| Self-healing | `services/self-healer/` e `TechChalegger3-gitops/platform/self-healer/` |
| Falha controlada e dados iniciais | `scripts/chaos-on-job.yaml`, `scripts/chaos-off-job.yaml` e `scripts/db-init-job.yaml` |
| Diagrama de arquitetura | `docs/arquitetura-fase4.drawio` e `docs/arquitetura-fase4.png` |
| Guia de execução e checklist | `docs/fase4/GUIA-FASE4.md` e `docs/fase4/CHECKLIST-VALIDACAO.md` |

---

## 8. Estado final

No teste final injetei a falha no auth e acompanhei o ciclo inteiro sem tocar em nada: o erro subiu no dashboard, o alerta passou de Pending para Firing, o PagerDuty abriu o incidente, o Discord recebeu o aviso, o self-healer reiniciou o serviço e o pod novo ficou pronto em cerca de 15 segundos. Minutos depois, o alerta voltou para Normal sozinho.

O que eu levo desta fase é que um alerta que nunca dispara é pior do que não ter alerta, porque passa a sensação de que está tudo bem. Observabilidade só tem valor quando dá para confiar no sinal e quando esse sinal vira ação.
