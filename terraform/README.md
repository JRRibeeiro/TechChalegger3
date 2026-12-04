# Infraestrutura

Terraform de todo o ambiente do ToggleMaster. Comecei na Fase 3, passando para código o que na Fase 2 era script bash e clique no console. Na Fase 4 entrou o `observability.tf`.

## Ordem de execução

O bucket que guarda o state precisa existir antes do projeto principal rodar, então são duas partes, e a primeira roda uma vez só.

### 1. Bootstrap

```bash
cd bootstrap
terraform init
terraform apply -var="bucket_name=SEU-BUCKET-UNICO-AQUI"
```

O nome do bucket precisa ser único no mundo, não só na sua conta.

No AWS Academy esse apply cria o bucket e depois falha com `AccessDenied` no `GetBucketObjectLockConfiguration`, por causa de uma SCP do lab. Comigo foi assim, e criei o bucket, o versionamento, a criptografia e o bloqueio de acesso público pela AWS CLI. O caso está descrito no README principal.

### 2. Backend

Em `backend.tf`, troque o nome do bucket pelo seu. O que está lá é o meu.

### 3. Projeto principal

Copie o `terraform.tfvars.example` para `terraform.tfvars` e preencha as chaves da Fase 4 (Datadog, PagerDuty e Discord). O `.gitignore` não deixa esse arquivo subir.

O apply é em duas etapas, porque o provider do Kubernetes depende do cluster que o próprio apply cria:

```bash
terraform init
terraform apply -target=module.eks
terraform apply
```

RDS e ElastiCache levam uns 15 minutos para ficar disponíveis e o EKS mais uns 10. O apply completo fica entre 25 e 30 minutos.

### 4. kubectl

O comando pronto sai no output `kubeconfig_command`.

## Decisões

Os três RDS ficam em subnet privada e só aceitam conexão do security group dos nós. Na Fase 2 eles subiram com `--publicly-accessible`, abertos para a internet.

As senhas saem do `random_password`, ficam só no state remoto e o próprio Terraform cria os Secrets no cluster. Nenhum arquivo versionado tem credencial, nem aqui nem no repositório de GitOps.

O launch template fixa `http_put_response_hop_limit = 2`. Na Fase 2 os pods não alcançavam o metadata service porque o limite era 1, e a correção manual durava até o autoscaling criar um nó novo, que nascia com o problema de novo.

O Academy não deixa o Terraform criar role nem policy de IAM. O módulo do EKS lê a LabRole por data source e usa no cluster e no node group. Numa conta normal, é aqui que entrariam os `aws_iam_role`.

O NAT Gateway vem desligado (`enable_nat_gateway = false`) porque cobra por hora e o crédito do Academy é curto. Sem ele os nós ficam em subnet pública, para conseguir puxar imagem do ECR, e só os bancos ficam privados. A mesma variável decide a subnet dos nós, então ligando o NAT eles passam para a subnet privada.

## Estrutura

```
bootstrap/             bucket S3 do state (roda uma vez)
modules/network/       VPC, subnets, IGW, route tables e NAT opcional
modules/eks/           cluster, node group, launch template e addons
modules/data-stores/   3 RDS, Redis, DynamoDB, SQS e security groups
modules/ecr/           um repositório por serviço, tag imutável e scan on push
main.tf                junta os módulos e cria namespace, Secrets, ConfigMaps e o ArgoCD
observability.tf       namespace monitoring e Secrets da Fase 4
backend.tf             state remoto no S3 com use_lockfile
variables.tf, outputs.tf, versions.tf
```
