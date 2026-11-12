variable "region" {
  description = "Regiao AWS onde tudo sera criado"
  type        = string
  default     = "us-east-1"
}

variable "project" {
  description = "Prefixo usado no nome de todos os recursos"
  type        = string
  default     = "togglemaster"
}

variable "vpc_cidr" {
  description = "Bloco de enderecos da VPC"
  type        = string
  default     = "10.0.0.0/16"
}

variable "lab_role_name" {
  description = "Role existente do AWS Academy. O Terraform apenas le, nunca cria"
  type        = string
  default     = "LabRole"
}

variable "enable_nat_gateway" {
  description = "NAT custa por hora. Com false, os nos ficam em subnet publica e so os bancos ficam privados"
  type        = bool
  default     = false
}

variable "cluster_version" {
  description = "Versao do Kubernetes no EKS. A 1.31 da Fase 3 saiu do suporte padrao (custa 6x mais por hora) e perde o suporte estendido em 26/11/2026"
  type        = string
  default     = "1.35"
}

variable "node_instance_type" {
  description = "Tipo de instancia dos nos. t3.medium aceita no maximo 17 pods por no e nao comporta a stack de observabilidade da Fase 4"
  type        = string
  default     = "t3.large"
}

variable "node_desired_size" {
  type    = number
  default = 2
}

variable "node_min_size" {
  type    = number
  default = 2
}

variable "node_max_size" {
  type    = number
  default = 4
}

variable "services" {
  description = "Os 5 microsservicos do ToggleMaster"
  type        = list(string)
  default = [
    "auth-service",
    "flag-service",
    "targeting-service",
    "evaluation-service",
    "analytics-service",
    "self-healer",
  ]
}

variable "databases" {
  description = "Um RDS PostgreSQL por servico que precisa de banco"
  type = map(object({
    username = string
    db_name  = string
  }))
  default = {
    auth = {
      username = "auth_user"
      db_name  = "auth_db"
    }
    flags = {
      username = "flags_user"
      db_name  = "flags_db"
    }
    targeting = {
      username = "targeting_user"
      db_name  = "targeting_db"
    }
  }
}

variable "argocd_chart_version" {
  description = "Versao do chart do ArgoCD (10.9.6 = Argo CD v3.5). A 7.7.11 da Fase 3 era o Argo CD 2.13, fora de suporte"
  type        = string
  default     = "10.9.6"
}

# ---------------------------------------------------------------------
# Fase 4: chaves das ferramentas externas de observabilidade.
#
# Nenhuma delas tem valor padrao e nenhuma vai para o git: preencha em
# terraform.tfvars (ignorado pelo .gitignore) a partir do exemplo
# terraform.tfvars.example. O Terraform transforma em Secret no cluster.
# ---------------------------------------------------------------------

variable "newrelic_license_key" {
  description = "License key de ingestao do New Relic (tipo INGEST - LICENSE). O OTel Collector usa no header api-key"
  type        = string
  sensitive   = true
}

variable "newrelic_otlp_endpoint" {
  description = "Endpoint OTLP do New Relic. Conta na regiao EU usa https://otlp.eu01.nr-data.net"
  type        = string
  default     = "https://otlp.nr-data.net"
}

variable "pagerduty_routing_key" {
  description = "Integration key (Events API v2) do servico no PagerDuty. O Grafana abre o incidente com ela"
  type        = string
  sensitive   = true
}

variable "discord_webhook_url" {
  description = "URL do webhook do canal do Discord que recebe as notificacoes (ChatOps)"
  type        = string
  sensitive   = true
}
