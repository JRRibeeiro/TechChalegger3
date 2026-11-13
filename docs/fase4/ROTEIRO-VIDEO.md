# Roteiro do vídeo - Fase 4

Objetivo: mostrar cada requisito do enunciado funcionando na prática, em cerca de 13 minutos (limite de 25). A versão de gravação, com a mesma ordem e as falas, está em PDF fora do repositório.

## Preparação

**Terminais**

| Tela | O que é | Comando |
|---|---|---|
| 1 | Port-forward do Grafana | `kubectl -n monitoring port-forward svc/kube-prometheus-stack-grafana 3000:80` |
| 2 | Comandos | `cd C:\dev\TechChalleger\TechChalegger3\scripts` e `cls` |
| 3 | Logs do self-healer | `kubectl -n monitoring logs -l app=self-healer -f --tail=5` |
| 4 | Pods do auth-service | `kubectl -n techchallenger get pods -l app=auth-service -w` |

**Navegador**

| Aba | O que é | Onde |
|---|---|---|
| 1 | Diagrama | arquitetura-fase4.png aberto em tela cheia (exportado do draw.io) |
| 2 | Grafana · Dashboard | localhost:3000 → Dashboards → "ToggleMaster - Observabilidade (Fase 4)" · Last 15 minutes · refresh 10s |
| 3 | Grafana · Alertas | localhost:3000/alerting/list → expanda a pasta ToggleMaster |
| 4 | Datadog · Service Map | APM → Service Map (env: academy) |
| 5 | Datadog · Traces | APM → Traces, busca: service:evaluation-service |
| 6 | PagerDuty · Incidents | lista de incidentes do serviço |
| 7 | Discord | canal que recebe os alertas, rolado até o fim |
| 8 | GitHub · gitops | github.com/JRRibeeiro/TechChalegger3-gitops, raiz do repositório |

**Checklist antes de gravar**

- Tela 4 mostra o auth-service 1/1 Running, e a Aba 2 mostra o erro 5xx do auth em 0% (verde).
- Na Tela 2: kubectl -n techchallenger logs deploy/loadgen --tail=3 mostra eval=200 auth=200.
- Aba 3 com o alerta em Normal. Aba 6 sem incidente aberto (resolva o do ensaio). Aba 7 rolada até o fim.
- Se ensaiou o incidente antes, espere o erro da Aba 2 voltar a 0% antes de apertar REC.
- Notificações do Windows em "Não perturbe". Zoom do navegador em 110-125% e fonte dos terminais grande.

---

## Bloco 0. Abertura e arquitetura (0:00, ~1:15)

- **Aba 1** (Diagrama)
  > Olá! Eu sou o Jean Roberto, e este é o Tech Challenge da Fase 4 da pós em DevOps e Arquitetura Cloud da FIAP. O tema é observabilidade e resposta ativa a incidentes: não basta enxergar o problema, o sistema precisa detectar a própria falha e se recuperar sozinho.
- Aponte com o mouse a parte de cima do diagrama (Pipeline e AWS · EKS).
  > A base é o ToggleMaster, uma plataforma de feature flags com cinco microsserviços: auth e evaluation em Go; flag, targeting e analytics em Python, rodando no Amazon EKS. Essa parte de cima vem da Fase 3: infraestrutura em Terraform, pipeline com DevSecOps e entrega por GitOps com o ArgoCD.
- Aponte a faixa tracejada de baixo.
  > A Fase 4 é esta camada de baixo. Os cinco serviços mandam traces, métricas e logs via OpenTelemetry para um Collector, que entrega cada sinal no lugar certo: Prometheus e Loki dentro do cluster, com o Grafana por cima, e o Datadog como APM. À direita, a resposta ativa: um alerta que aciona o PagerDuty, o Discord e um self-healer que corrige o serviço sozinho. Vou mostrar tudo isso funcionando.

## Bloco 1. O que está no ar: cluster e GitOps (1:15, ~1:15)

- **Tela 2** (Comandos)

  ```
  kubectl get nodes
  kubectl get pods -n techchallenger
  ```

  > Aqui o cluster: dois nós, os cinco microsserviços no ar e o gerador de tráfego, que simula usuários o tempo todo pra gente ter dados reais.

  ```
  kubectl get pods -n monitoring
  ```

  > No namespace monitoring está a stack de observabilidade: o gateway e o agente do OpenTelemetry, o Prometheus, o Loki, o Grafana e o self-healer.

  ```
  kubectl get applications -n argocd
  ```

  > E nada disso foi instalado na mão. Cada componente é uma Application do ArgoCD, sincronizada a partir do repositório de GitOps. Tudo Synced e Healthy.

## Bloco 2. Grafana: métricas, recursos e logs (2:30, ~2:30)

- **Aba 2** (Grafana · Dashboard)
  > Esse é o dashboard da Fase 4 no Grafana. Na linha de cima, a saúde do ecossistema: a taxa de erro do auth em zero, os pods no ar, as requisições por segundo e o volume de logs chegando no Loki.
- Role até a linha "Microsserviços (RED)".
  > Aqui as métricas RED de cada serviço: taxa de requisições, taxa de erro e latência p95. Um detalhe importante: nenhum serviço calcula essas métricas. Quem gera é o próprio OTel Collector, a partir dos traces, com o conector spanmetrics. É essa mesma métrica que o alerta vai usar daqui a pouco.
- Role até "Recursos do cluster".
  > Em recursos, CPU e memória de cada pod, coletados pelo Prometheus.
- Role até "Logs em tempo real" e clique numa linha de log pra abrir os detalhes.
  > E os logs ao vivo de todos os microsserviços. O agente do OpenTelemetry roda em cada nó, coleta o log de todos os pods e centraliza no Loki. Métricas, logs e traces: os três sinais num lugar só.
- Volte ao topo do dashboard.

## Bloco 3. Datadog: Service Map e trace distribuído (5:00, ~2:30)

- **Aba 4** (Datadog · Service Map)
  > O mesmo pipeline também alimenta o Datadog. Esse é o Service Map: o Datadog montou sozinho, só olhando os traces, o desenho das dependências entre os serviços.
- Clique no evaluation-service.
  > O evaluation chama o flag e o targeting; esses dois validam a chave no auth; e o evaluation publica o resultado numa fila SQS, que o analytics consome.
- **Aba 5** (Datadog · Traces)
- Abra um trace com várias barras (o flame graph mais comprido).
  - *Atenção: Traces com só 2 ou 3 spans vieram do cache do Redis (30s). Procure um com mais barras: esse passou pela cadeia inteira.*
  > Aqui um trace distribuído de uma avaliação de flag. Dá pra seguir a requisição inteira: entra no evaluation, vai no flag-service e no targeting, cada um valida a chave no auth, e termina publicando na fila. Cada barra é um span, com a latência de cada etapa.
  - *Atenção: Só fale a frase abaixo se o analytics aparecer no mesmo trace.*
  > E o trace continua do outro lado da fila, no analytics: o contexto atravessa o SQS.
  > E o código não fica amarrado ao Datadog: os serviços falam OpenTelemetry com o Collector. Trocar de fornecedor é mudar a configuração do Collector, não o código.

## Bloco 4. O incidente e a autocorreção (7:30, ~4:00) - clímax

- **Aba 2** (Grafana · Dashboard)
  > Agora a parte principal. O auth está saudável, erro zero. Vou injetar uma falha controlada: um modo de caos que faz o auth responder erro 500 em todas as validações.
- **Tela 2** (Comandos)

  ```
  kubectl delete job chaos-on -n techchallenger --ignore-not-found
  kubectl apply -f chaos-on-job.yaml
  ```

  > Falha injetada. A partir daqui eu não toco em mais nada: só observo o sistema reagir.
- **Aba 2** (Grafana · Dashboard)
  - *Atenção: O número leva cerca de 1 minuto pra subir. Pode falar devagar ou pausar.*
  > A taxa de erro do auth dispara e o card fica vermelho. E repara no painel de erro por serviço: o flag e o targeting também começam a falhar, porque dependem do auth. É a falha em cascata, visível na hora.
- **Aba 3** (Grafana · Alertas)
  > No alerting, a regra do auth sai de Normal, passa por Pending e vira Firing quando o erro fica acima de cinco por cento por um minuto. Esse minuto de espera evita acionar alguém por um pico isolado.
  - *Atenção: Se ainda estiver em Pending, espere virar Firing antes de seguir.*
- **Aba 6** (PagerDuty · Incidents)
  > O PagerDuty abriu o incidente automaticamente: é o plantão sendo acionado.
- **Aba 7** (Discord)
  > Ao mesmo tempo, a notificação chega no Discord com o detalhe do alerta. É o ChatOps: o time inteiro fica sabendo no canal.
- **Tela 3** (Logs do self-healer)
  > E aqui está a resposta ativa. O mesmo alerta chamou o webhook do self-healer, que executou o runbook sozinho: recebeu o alerta, rodou o rollout restart do auth-service e esperou o pod novo ficar pronto. Ninguém encostou no teclado.
- **Tela 4** (Pods do auth-service)
  > Os pods do auth sendo recriados: o antigo encerra e o novo sobe pronto em segundos. E como o caos vivia só na memória do pod antigo, o pod novo já nasce saudável.
- **Aba 2** (Grafana · Dashboard)
- Mostre o gráfico "Erro 5xx do auth-service (%)".
  > Desde o restart nenhuma requisição falha mais. A curva desce aos poucos porque a taxa é uma média dos últimos cinco minutos, e vai zerar sozinha.
  - *Atenção: A curva leva alguns minutos pra chegar a 0%. Pause a gravação aqui e retome quando estiver em 0%, ou corte esse trecho na edição.*
- **Aba 7** (Discord)
  > No Discord, o self-healer avisa o que fez, e o Grafana manda a mensagem de resolvido.
- **Aba 3** (Grafana · Alertas)
  > O alerta volta pra Normal. Detecção, notificação e correção sem intervenção humana: o tempo de recuperação cai de minutos pra segundos.
  - *Atenção: Garantia, pode ficar fora do vídeo: desligue o caos explicitamente na Tela 2.*

  ```
  kubectl delete job chaos-off -n techchallenger --ignore-not-found
  kubectl apply -f chaos-off-job.yaml
  ```


## Bloco 5. Onde está cada coisa no repositório (11:30, ~1:00)

- **Aba 8** (GitHub · gitops)
- Clique na pasta platform/ e passe o mouse pelas subpastas.
  > Pra fechar a parte técnica, onde está cada coisa. No repositório de GitOps, a pasta platform tem toda a stack de observabilidade: o OTel Collector, o Prometheus com o Grafana, o Loki, o alerta e o dashboard como código, e o self-healer. No repositório da aplicação estão a instrumentação dos serviços, o código do self-healer e o Terraform. Tudo versionado e reproduzível.

## Bloco 6. Encerramento (12:30, ~0:45)

- **Aba 1** (Diagrama)
  > Duas decisões técnicas pra registrar: escolhi o Datadog pela relevância no mercado e pela ingestão nativa de OpenTelemetry, e o PagerDuty porque o Opsgenie foi descontinuado para novas contas. O aprendizado que levo desta fase é que observabilidade só tem valor quando vira ação. Ver o sistema detectar a própria falha e se corrigir sozinho é o que separa ter monitoramento de ser operável de verdade. Muito obrigado!
