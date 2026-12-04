# TechChalegger3 (Fases 3 e 4)

Repositório das Fases 3 e 4 do Tech Challenge da pós em DevOps e Arquitetura Cloud da FIAP, em cima do ToggleMaster da [Fase 2](https://github.com/JRRibeeiro/TechChalegger2). Aqui ficam o código dos serviços, o Terraform e os pipelines. Os manifestos do Kubernetes ficam no [TechChalegger3-gitops](https://github.com/JRRibeeiro/TechChalegger3-gitops).

## Fase 4: observabilidade e resposta a incidentes

Na Fase 4 instrumentei os cinco serviços e montei a observabilidade em cima do que a Fase 3 já tinha. O que entrou:

- OpenTelemetry nos cinco serviços. No Go (auth e evaluation) usei o SDK com o middleware HTTP e criei spans para Redis, PostgreSQL e SQS, propagando o contexto até o analytics pela fila. No Python (flag, targeting e analytics) a instrumentação é automática.
- Um OTel Collector em dois papéis: um gateway (Deployment), que recebe tudo e distribui, e um agente (DaemonSet), que coleta os logs dos pods. Nenhum serviço fala direto com os backends.
- Prometheus, Loki e Grafana no próprio cluster, instalados por Helm a partir do repositório de GitOps, com um dashboard próprio.
- Datadog como APM, recebendo OTLP do Collector, com trace distribuído e service map.
- Um alerta para quando o erro 5xx do auth-service passa de 5%: ele abre incidente no PagerDuty, avisa no Discord e chama o self-healer, que faz o rollout restart do serviço.

O passo a passo para subir e demonstrar está no [guia da Fase 4](docs/fase4/GUIA-FASE4.md). O relatório da entrega está em [`docs/fase4/RELATORIO-FASE4.md`](docs/fase4/RELATORIO-FASE4.md) e o vídeo em <https://youtu.be/CUWHxNbKLSI>.

O restante deste README é da Fase 3 e continua valendo.

## Contexto da Fase 3

A Fase 2 terminou com os microsserviços do ToggleMaster funcionando na AWS, mas montados na mão: os recursos saíam de script bash e de clique no console, o deploy era `kubectl apply` direto da máquina, as senhas de banco ficavam em texto plano nos manifestos e recriar o ambiente de homologação levava dias.

Na Fase 3 passei esse ambiente inteiro para código e acrescentei o que a Fase 2 não tinha: análise de segurança dentro do pipeline e entrega contínua por GitOps.

Os serviços são os mesmos da Fase 2, sem mudança de contrato:

- auth-service (Go): emite e valida as API keys
- flag-service (Python/Flask): CRUD das flags
- targeting-service (Python/Flask): regras de segmentação
- evaluation-service (Go): avalia a flag, usa cache no Redis e publica o evento na fila
- analytics-service (Python): consome a fila e grava no DynamoDB

No AWS Academy o Terraform não pode criar role nem policy de IAM, então o cluster e os node groups usam a `LabRole` que já existe na conta, lida por data source.

## Problemas que apareceram na Fase 3

### CVE crítica no Go usado para compilar o auth-service

O Trivy barrou o pipeline no scan da imagem com uma vulnerabilidade CRITICAL. O Dockerfile compilava com `golang:1.22-alpine`, e essa versão do Go tem a CVE-2025-68121 no `crypto/tls`, ligada à validação incorreta de certificado na retomada de sessão TLS. Troquei a imagem do estágio de build para `golang:1.24-alpine`, que já vem com a correção.

### CVEs no sistema da imagem base do flag-service

Mesmo bloqueio, agora no `flag-service`, apontando para o pacote `perl-base` do Debian. A `python:3.11-slim` do estágio final não recebia atualização dos pacotes do sistema no build, só as dependências Python. Coloquei `apt-get update && apt-get upgrade -y` no estágio final do Dockerfile dos três serviços Python.

### Bucket do state barrado pela política do AWS Academy

O `terraform apply` do bootstrap falhava com `AccessDenied` na chamada `GetBucketObjectLockConfiguration`, citando uma Service Control Policy. Depois de criar o bucket, o provider da AWS sempre faz uma leitura da configuração de Object Lock, e o Academy bloqueia exatamente essa chamada, mesmo com o bucket já criado. Acabei criando o bucket, o versionamento, a criptografia e o bloqueio de acesso público direto pela AWS CLI, fora do Terraform. Como o bucket é criado uma vez só, não valia a pena brigar com a política da conta.

### Corrida entre os 5 pipelines no repositório de GitOps

O último passo do pipeline, o `git push` no repositório de manifestos, falhava com `cannot lock ref 'refs/heads/main'` quando dois serviços terminavam o build ao mesmo tempo. Os workflows rodam em paralelo e cada um clona, edita e dá push no mesmo branch. O primeiro passa e os outros chegam com a base desatualizada. Agora o passo de commit tenta de novo quando o push é recusado, com `git fetch` e `git rebase` antes. Como cada serviço só mexe no próprio `deployment.yaml`, o rebase nunca encontra conflito.

### Apply em uma etapa só quebrando no provider do Kubernetes

Um `terraform apply` direto, com nada criado ainda, falha na configuração do provider Kubernetes. O endpoint e o certificado que ele usa para autenticar são atributos do cluster EKS que esse mesmo apply ainda vai criar, e o Terraform não consegue planejar um provider que depende de um recurso do próprio plano. Por isso o apply é feito em duas etapas: `terraform apply -target=module.eks` primeiro e depois `terraform apply` sem alvo.

### Hop limit do IMDS

Na Fase 2 os pods não alcançavam o metadata service da instância porque o limite de saltos vinha em 1. Cada nó novo do autoscaling nascia com o mesmo problema, e a correção manual precisava ser repetida. Agora o launch template dos nós já fixa `http_put_response_hop_limit = 2`, então todo nó novo nasce com acesso à LabRole via IMDS.

## Arquitetura

![Arquitetura da Fase 3](docs/arquitetura-fase3.png)

Na Fase 4 a observabilidade e a resposta a incidentes entraram sobre a mesma base:

![Arquitetura da Fase 4](docs/arquitetura-fase4.png)

As fontes editáveis dos dois diagramas (draw.io) estão em `docs/arquitetura-fase3.drawio` e `docs/arquitetura-fase4.drawio`.

Uma mudança no código chega ao cluster por este caminho: push no TechChalegger3, pipeline (build, lint, SCA e SAST, build da imagem e scan do Trivy), imagem no ECR, tag reescrita no TechChalegger3-gitops e sincronização pelo ArgoCD. O repositório de manifestos não tem nenhuma credencial.

## Infraestrutura como código

Terraform modular, com os módulos `network`, `eks`, `data-stores` e `ecr` amarrados pela raiz do projeto. A ordem de execução está no [README do Terraform](terraform/README.md).

Algumas decisões:

- Na Fase 2 os RDS subiam com `publicly_accessible = true`. Agora ficam em subnet privada e só aceitam conexão do security group dos nós do cluster.
- As senhas saem do `random_password`, ficam só no state remoto e chegam ao cluster como Secret criado pelo próprio Terraform. Nenhum dos dois repositórios versiona credencial.
- State remoto no S3, com lock pelo `use_lockfile` (disponível a partir do Terraform 1.10).
- O NAT vem desligado porque cobra por hora e o crédito do Academy é curto. Os nós ficam em subnet pública para conseguir puxar imagem do ECR e só os bancos ficam privados. Uma variável liga o NAT e leva os nós para a subnet privada.

```bash
cd terraform/bootstrap && terraform apply    # bucket do state, uma vez só
cd ../
terraform apply -target=module.eks           # cluster primeiro
terraform apply                              # o restante
```

## Pipeline DevSecOps e GitOps

Cada serviço tem um workflow curto que chama o mesmo `ci-reusable.yml`, com filtro de caminho para que uma mudança em um serviço não dispare o pipeline dos outros.

Os estágios são build e teste, lint (golangci-lint ou flake8), SCA e SAST (Trivy em modo filesystem, gosec ou bandit), build e scan da imagem (Trivy em modo image), push com a tag do commit e, por último, o passo de GitOps, que reescreve a tag no repositório de manifestos. Qualquer vulnerabilidade CRITICAL derruba o pipeline antes do push no ECR, e os dois primeiros problemas da lista acima foram exatamente isso acontecendo.

O pipeline não faz deploy. Quem aplica no cluster é o ArgoCD, observando o `TechChalegger3-gitops`, que só tem Deployment, Service, HPA e Ingress, além da stack de observabilidade a partir da Fase 4. Secrets e ConfigMaps não ficam lá: o Terraform cria direto no cluster.

## Retomando o lab (AWS Academy)

A cada Start Lab a credencial muda e precisa ser atualizada em dois lugares:

1. No `~/.aws/credentials`, colando a credencial nova.
2. Nos secrets `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` e `AWS_SESSION_TOKEN` do GitHub, senão o pipeline não consegue logar no ECR. O `scripts/atualizar-secrets.sh` lê o `~/.aws/credentials` e atualiza os três com o `gh`.

Depois é só conferir:

```bash
aws sts get-caller-identity
kubectl get nodes                          # aguardar Ready
kubectl get pods -n techchallenger         # aguardar todos 1/1
kubectl get applications -n argocd         # aguardar Synced
curl -i http://<load-balancer>/auth/health # esperado: 200
```

## Segurança

- Vulnerabilidade CRITICAL em dependência (SCA) ou na imagem final interrompe o pipeline antes do push no ECR.
- Análise estática do código por linguagem: `gosec` nos serviços Go e `bandit` nos serviços Python.
- SBOM em CycloneDX a cada execução.
- Nenhuma credencial em repositório, nem no de código nem no de manifestos. Os Secrets nascem no Terraform e vão direto para o cluster.
- Tag imutável no ECR, com o hash do commit, nunca `latest`.

## Entrega da Fase 3

Na entrega da Fase 3 o cluster rodava com 2 nós e os 5 serviços, os 6 Applications do ArgoCD (os cinco serviços e o Ingress) estavam sincronizados com o repositório de GitOps e o fluxo inteiro tinha sido validado: push no código, imagem no ECR com a tag do commit, tag reescrita no repositório de manifestos e o ArgoCD sincronizando sozinho, sem nenhum `kubectl apply` manual.
