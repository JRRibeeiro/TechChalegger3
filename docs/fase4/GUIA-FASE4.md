# Guia de execução - Fase 4 (Observabilidade e Resposta Ativa)

Este guia leva o projeto do zero até a demonstração completa do incidente.
Ele parte do ambiente da Fase 3 (cluster EKS por Terraform, entrega por GitOps
com ArgoCD) e adiciona a camada de observabilidade.

Ordem resumida:

1. Criar as contas externas e pegar três chaves (Datadog, PagerDuty, Discord)
2. Preencher `terraform/terraform.tfvars`
3. Gerar o `go.sum` dos dois serviços Go (uma vez)
4. Abrir o lab, aplicar o Terraform e dar push no código
5. Aplicar os Applications do ArgoCD
6. Inicializar os bancos e semear uma flag
7. Validar cada peça
8. Demonstrar o incidente de ponta a ponta

---

## 0. A arquitetura em uma olhada

```
  microsserviços (SDK/auto-instrumentação OTel)
        |  OTLP (traces, métricas)
        v
  +----------------------+        logs de todos os pods
  |   OTel Collector     | <--- OTel Collector (agente, DaemonSet, filelog)
  |   gateway (central)  |
  +----------+-----------+
       |          |            \
 traces|   métricas|       logs  \ traces+métricas+logs
       v          v              v
   Datadog     Prometheus      Loki        Datadog (APM)
   (APM)       (métricas)      (logs)
                   |             |
                   +------+------+
                          v
                      Grafana  (dashboard + alertas)
                          |
            alerta de erro 5xx do auth-service dispara
                          |
        +-----------------+------------------+
        v                 v                  v
    PagerDuty         Discord            self-healer
    (incidente)       (ChatOps)          (webhook)
                                            |
                                            v
                          kubectl rollout restart deployment/auth-service
```

O OTel Collector gateway é a peça central exigida: nenhum serviço fala com o
Datadog, o Prometheus ou o Loki diretamente. Todos mandam a telemetria para o
gateway, e ele roteia para cada destino.

---

## 1. Contas externas e as três chaves

### 1.1 Datadog (APM)

1. Crie a conta em <https://www.datadoghq.com/> (o trial de 14 dias inclui o
   APM).
2. Anote o **site** da conta pela URL: `app.datadoghq.com` = `datadoghq.com`,
   `us5.datadoghq.com` = `us5.datadoghq.com`, `app.datadoghq.eu` =
   `datadoghq.eu`. É o `datadog_site`.
3. Em **Organization Settings > API Keys**, copie uma chave (ou crie uma nova).
   É o `datadog_api_key`. Atenção: é a **API Key**, não a Application Key.

### 1.2 PagerDuty (gerenciamento de incidente)

1. Crie a conta gratuita em <https://www.pagerduty.com/sign-up/> (o free vai
   até 5 usuários).
2. Vá em **Services > Service Directory > New Service**.
3. Nome: `togglemaster`. Em **Integrations**, escolha **Events API V2**.
4. Depois de criar, abra o serviço, aba **Integrations**, e copie a
   **Integration Key** (uma sequência de 32 caracteres). É o
   `pagerduty_routing_key`.

### 1.3 Discord (ChatOps)

1. No seu servidor do Discord, escolha um canal (ex.: `#incidentes`).
2. **Editar canal** (a engrenagem) > **Integrações** > **Webhooks** >
   **Novo webhook**.
3. Dê um nome (ex.: `ToggleMaster Alertas`) e clique em **Copiar URL do
   webhook**. É o `discord_webhook_url`.

---

## 2. Preencher o terraform.tfvars

Na pasta `terraform/`:

```bash
cd terraform
cp terraform.tfvars.example terraform.tfvars
```

Abra o `terraform.tfvars` e cole as três chaves. Esse arquivo é ignorado pelo
git (o `.gitignore` bloqueia `*.tfvars`), então as chaves nunca sobem para o
repositório.

---

## 3. Gerar o go.sum dos serviços Go (uma vez)

A instrumentação adicionou dependências novas (OpenTelemetry) ao `auth-service`
e ao `evaluation-service`. É preciso gerar o `go.sum` uma vez antes do primeiro
push. Com o Docker aberto, na raiz do repositório:

No Windows (PowerShell):

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\go-mod-tidy.ps1
```

No Linux/WSL:

```bash
bash scripts/go-mod-tidy.sh
```

O script roda `go mod tidy` nos dois serviços (usando um contêiner `golang`
se você não tiver o Go instalado) e mostra os arquivos atualizados.

---

## 4. Lab, Terraform e push

### 4.1 Retomar o lab do AWS Academy

A cada **Start Lab** a credencial expira. Repita o que a Fase 3 já fazia:

1. Cole a credencial nova em `~/.aws/credentials`.
2. Atualize os secrets da AWS no GitHub (senão o pipeline não loga no ECR):

```bash
bash scripts/atualizar-secrets.sh
```

### 4.2 Aplicar o Terraform

O Terraform agora cria também os namespaces `monitoring`, os Secrets das
ferramentas de observabilidade e o repositório ECR do `self-healer`. A ordem é
a mesma da Fase 3 (duas etapas por causa do provider Kubernetes):

```bash
cd terraform
terraform init
terraform apply -target=module.eks    # cria o cluster primeiro
terraform apply                        # cria o restante, Secrets e namespaces
```

> Observação: os nós agora são `t3.large` e o EKS subiu para a versão 1.35.
> O `t3.medium` da Fase 3 não comporta a stack de observabilidade (limite de
> pods por nó).

### 4.3 Conectar o kubectl e dar push

```bash
aws eks update-kubeconfig --region us-east-1 --name togglemaster-cluster
```

Faça o commit e o push do código (serviços instrumentados + self-healer). Isso
dispara os pipelines, que constroem as imagens, publicam no ECR e escrevem as
tags novas no repositório de GitOps:

```bash
git add -A && git commit -m "fase 4: observabilidade"
git push            # repositório de código (TechChalegger3)
```

No repositório de GitOps, faça o mesmo (a stack de observabilidade está lá):

```bash
cd ../TechChalegger3-gitops
git add -A && git commit -m "fase 4: stack de observabilidade"
git push
```

---

## 5. Aplicar os Applications do ArgoCD

O ArgoCD já está instalado (pelo Terraform). Aplique os Applications, inclusive
os novos da observabilidade:

```bash
kubectl apply -f argocd/
```

Acompanhe a sincronização (pode levar alguns minutos na primeira vez, porque o
ArgoCD baixa os Helm charts):

```bash
kubectl get applications -n argocd
```

Espere todos ficarem `Synced` e `Healthy`. A ordem de subida é controlada por
sync-waves: primeiro o kube-prometheus-stack, depois Loki e os coletores, por
último o dashboard, os alertas e o self-healer.

---

## 6. Inicializar os bancos e semear uma flag

Se os bancos ainda não têm schema (ambiente novo):

```bash
bash scripts/init-dbs.sh
```

Semeie uma flag e uma regra para o `/evaluate` responder algo interessante
(o gerador de tráfego usa a flag `demo-flag`). Primeiro gere uma API key:

```bash
# pega a MASTER_KEY do secret
MK=$(kubectl -n techchallenger get secret auth-service-secret -o jsonpath='{.data.MASTER_KEY}' | base64 -d)
# descobre o endereço do Load Balancer do Ingress
LB=$(kubectl -n ingress-nginx get svc ingress-nginx-controller -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')

# cria uma API key
curl -s -X POST "http://$LB/auth/admin/keys" -H "Authorization: Bearer $MK" \
  -H 'Content-Type: application/json' -d '{"name":"demo"}'
```

Guarde a `key` retornada e use-a para criar a flag e a regra:

```bash
KEY=tm_key_xxxxx   # a chave que acabou de sair
curl -s -X POST "http://$LB/flags"  -H "Authorization: Bearer $KEY" \
  -H 'Content-Type: application/json' -d '{"name":"demo-flag","is_enabled":true}'
curl -s -X POST "http://$LB/rules"  -H "Authorization: Bearer $KEY" \
  -H 'Content-Type: application/json' -d '{"flag_name":"demo-flag","rules":{"type":"PERCENTAGE","value":50}}'
```

**Atalho pelo próprio cluster (funciona no Windows e dispensa o endereço do
Load Balancer):** o Job `scripts/db-init-job.yaml` faz tudo isso de uma vez e
pode ser repetido sem efeito colateral. Ele cria as tabelas, semeia a
`demo-flag` com a regra de 50% e **cadastra no auth a chave de serviço do
evaluation** (`SERVICE_API_KEY`). Sem esse cadastro, o evaluation recebe 401 ao
chamar o flag e o targeting, e o trace distribuído não se forma.

```bash
kubectl apply -f scripts/db-init-job.yaml
kubectl -n techchallenger logs job/db-init   # termina com == DB-INIT OK
```

---

## 7. Validar cada peça

```bash
kubectl get pods -n techchallenger     # 5 serviços + loadgen, todos Running
kubectl get pods -n monitoring         # prometheus, grafana, loki, otel-gateway, otel-agent, self-healer
kubectl get applications -n argocd     # todos Synced/Healthy
```

### Grafana (dashboard, métricas, logs)

```bash
kubectl -n monitoring port-forward svc/kps-grafana 3000:80
# senha do admin:
kubectl -n monitoring get secret grafana-admin -o jsonpath='{.data.admin-password}' | base64 -d; echo
```

Abra <http://localhost:3000> (usuário `admin`). Procure o dashboard
**ToggleMaster - Observabilidade (Fase 4)**. Com o gerador de tráfego rodando,
os painéis de requisições, recursos e logs ao vivo devem se mover.

Para ver logs direto no Loki: menu **Explore > fonte Loki >**
`{service_name="auth-service"}`.

### Datadog (APM, trace distribuído, service map)

No Datadog: **APM > Services**. Devem aparecer os 5 serviços (env `academy`).
Em **APM > Service Map**, clique no `evaluation-service` para ver o mapa de
dependências; em **APM > Traces**, filtre `service:evaluation-service` e abra um
trace de uma requisição ao `/evaluate`, que atravessa evaluation, flag,
targeting, auth, Redis e a fila até o analytics.

---

## 8. Demonstração do incidente (a prova real)

O gerador de tráfego já mantém o `/evaluate` sendo chamado, e cada chamada
valida a API key no `auth-service`. Vamos quebrar o `auth-service` de propósito.

```bash
# token de admin
MK=$(kubectl -n techchallenger get secret auth-service-secret -o jsonpath='{.data.MASTER_KEY}' | base64 -d)
LB=$(kubectl -n ingress-nginx get svc ingress-nginx-controller -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')

# liga o chaos: 100% de erro 5xx no auth-service
curl -s -X POST "http://$LB/auth/admin/chaos" -H "Authorization: Bearer $MK" \
  -H 'Content-Type: application/json' -d '{"error_rate": 1.0}'
```

A partir daí, em sequência:

1. O `auth-service` passa a responder 5xx. A taxa de erro no dashboard do
   Grafana sobe.
2. Em cerca de 1 a 2 minutos o alerta **auth-service: taxa de erro 5xx acima de
   5%** entra em **Firing**.
3. O alerta abre um incidente no **PagerDuty** e manda a notificação para o
   **Discord**.
4. Como o alerta tem o rótulo `self_healing=rollout-restart`, ele também chama o
   **self-healer**, que executa o `rollout restart` do `auth-service`.

Acompanhe o self-healer agindo:

```bash
kubectl -n monitoring logs -l app=self-healer -f
# em outra aba, veja os pods do auth reiniciando:
kubectl -n techchallenger get pods -l app=auth-service -w
```

O `rollout restart` sobe pods novos e limpos. Como o estado do chaos vive só na
memória do pod antigo, os pods novos nascem sem a falha e a taxa de erro volta
ao normal. O self-healer avisa no Discord quando o rollout termina.

> Se quiser repetir, lembre do cooldown: o self-healer só reinicia o mesmo
> deployment uma vez a cada 5 minutos (protege contra loop de reinício).

Para desligar o chaos manualmente (se precisar antes do self-healing):

```bash
curl -s -X DELETE "http://$LB/auth/admin/chaos" -H "Authorization: Bearer $MK"
```

---

## 9. Desligar o gerador de tráfego

Fora da demo, para não gastar o crédito do lab à toa:

```bash
kubectl -n techchallenger scale deployment/loadgen --replicas=0
```

Para destruir tudo no fim (como na Fase 3):

```bash
cd terraform
terraform destroy
```
