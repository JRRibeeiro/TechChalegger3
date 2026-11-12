# ---------------------------------------------------------------------
# Fase 4: observabilidade
#
# Mesmo principio da Fase 3: tudo que e segredo nasce aqui e vai direto
# para o cluster como Secret. O repositorio de GitOps so cita o NOME do
# Secret, nunca o valor. As ferramentas (Prometheus, Loki, Grafana e
# OTel Collector) sao instaladas pelo ArgoCD a partir do repo de GitOps.
# ---------------------------------------------------------------------

resource "kubernetes_namespace" "monitoring" {
  metadata {
    name = "monitoring"
  }
}

locals {
  monitoring_ns = kubernetes_namespace.monitoring.metadata[0].name
}

resource "random_password" "grafana_admin" {
  length  = 24
  special = false
}

# Token que o Grafana manda no webhook. Sem ele o self-healer recusa a chamada.
resource "random_password" "self_healer_token" {
  length  = 40
  special = false
}

# Usuario e senha do admin do Grafana (o chart le via admin.existingSecret).
resource "kubernetes_secret" "grafana_admin" {
  metadata {
    name      = "grafana-admin"
    namespace = local.monitoring_ns
  }

  data = {
    "admin-user"     = "admin"
    "admin-password" = random_password.grafana_admin.result
  }
}

# Variaveis de ambiente do Grafana usadas nos contact points provisionados
# (PagerDuty, Discord e webhook do self-healer).
resource "kubernetes_secret" "grafana_alerting" {
  metadata {
    name      = "grafana-alerting"
    namespace = local.monitoring_ns
  }

  data = {
    PAGERDUTY_ROUTING_KEY = var.pagerduty_routing_key
    DISCORD_WEBHOOK_URL   = var.discord_webhook_url
    SELF_HEALER_TOKEN     = random_password.self_healer_token.result
  }
}

# Chave e endpoint do New Relic, lidos pelo OTel Collector (gateway).
resource "kubernetes_secret" "newrelic" {
  metadata {
    name      = "newrelic-otlp"
    namespace = local.monitoring_ns
  }

  data = {
    NEW_RELIC_LICENSE_KEY   = var.newrelic_license_key
    NEW_RELIC_OTLP_ENDPOINT = var.newrelic_otlp_endpoint
  }
}

# Configuracao sensivel do self-healer (Runbook Automation).
resource "kubernetes_secret" "self_healer" {
  metadata {
    name      = "self-healer"
    namespace = local.monitoring_ns
  }

  data = {
    SELF_HEALER_TOKEN     = random_password.self_healer_token.result
    DISCORD_WEBHOOK_URL   = var.discord_webhook_url
    PAGERDUTY_ROUTING_KEY = var.pagerduty_routing_key
  }
}
