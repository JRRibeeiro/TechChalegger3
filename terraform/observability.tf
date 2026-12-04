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

resource "random_password" "self_healer_token" {
  length  = 40
  special = false
}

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

resource "kubernetes_secret" "datadog" {
  metadata {
    name      = "datadog-otlp"
    namespace = local.monitoring_ns
  }

  data = {
    DD_API_KEY = var.datadog_api_key
    DD_SITE    = var.datadog_site
  }
}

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
