"""
self-healer: Runbook Automation do ToggleMaster (Fase 4).

O que ele faz, em uma frase: quando o Grafana dispara um alerta marcado para
auto-correção, este serviço executa o runbook "reiniciar o deployment", que é
exatamente o que o comando abaixo faria, sem ninguém precisar acordar:

    kubectl rollout restart deployment/<nome> -n techchallenger

Fluxo completo:
    Grafana (alerta Firing) --webhook--> self-healer --API do Kubernetes--> rollout restart
                                              |--> Discord   (avisa o que fez)
                                              |--> PagerDuty (registra a mudança no incidente)

Proteções, para a automação não piorar um incidente:
    - token obrigatório no webhook (só o Grafana sabe o valor);
    - lista de deployments permitidos (allowlist);
    - cooldown por deployment: no máximo um restart a cada COOLDOWN_SECONDS;
    - permissão mínima no cluster (RBAC): só get e patch, só nos 5 deployments;
    - DRY_RUN=true registra o que faria, sem executar.
"""
import datetime
import hmac
import logging
import os
import threading
import time

import requests
from flask import Flask, jsonify, request

logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
log = logging.getLogger("self-healer")

# --- Configuração (vem do Deployment e do Secret criado pelo Terraform) ---
TOKEN = os.environ.get("SELF_HEALER_TOKEN", "")
TARGET_NAMESPACE = os.getenv("TARGET_NAMESPACE", "techchallenger")
ALLOWED_DEPLOYMENTS = {
    d.strip()
    for d in os.getenv(
        "ALLOWED_DEPLOYMENTS",
        "auth-service,flag-service,targeting-service,evaluation-service,analytics-service",
    ).split(",")
    if d.strip()
}
COOLDOWN_SECONDS = int(os.getenv("COOLDOWN_SECONDS", "300"))
ROLLOUT_TIMEOUT_SECONDS = int(os.getenv("ROLLOUT_TIMEOUT_SECONDS", "180"))
DISCORD_WEBHOOK_URL = os.getenv("DISCORD_WEBHOOK_URL", "")
PAGERDUTY_ROUTING_KEY = os.getenv("PAGERDUTY_ROUTING_KEY", "")
DRY_RUN = os.getenv("DRY_RUN", "false").lower() == "true"

# Rótulo que a regra de alerta precisa ter para acionar a auto-correção.
ACTION_LABEL = "self_healing"
ACTION_ROLLOUT_RESTART = "rollout-restart"

# Acesso à API do Kubernetes com a identidade do próprio pod (ServiceAccount).
K8S_API = "https://kubernetes.default.svc"
SA_DIR = "/var/run/secrets/kubernetes.io/serviceaccount"

if not TOKEN:
    raise SystemExit("SELF_HEALER_TOKEN é obrigatório")

app = Flask(__name__)
_last_restart = {}
_lock = threading.Lock()


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def k8s_request(method, path, **kwargs):
    # O token do ServiceAccount é renovado pelo kubelet: lê a cada chamada.
    with open(f"{SA_DIR}/token", encoding="utf-8") as f:
        sa_token = f.read().strip()
    headers = kwargs.pop("headers", {})
    headers["Authorization"] = f"Bearer {sa_token}"
    return requests.request(
        method,
        f"{K8S_API}{path}",
        headers=headers,
        verify=f"{SA_DIR}/ca.crt",
        timeout=10,
        **kwargs,
    )


def rollout_restart(deployment, reason):
    """Mesmo efeito do `kubectl rollout restart`.

    O kubectl não "reinicia" nada diretamente: ele grava a data atual numa
    anotação do template do pod. Como o template mudou, o Deployment cria
    pods novos e só derruba os antigos quando os novos ficam prontos
    (rolling update, sem indisponibilidade).
    """
    patch = {
        "spec": {
            "template": {
                "metadata": {
                    "annotations": {
                        "kubectl.kubernetes.io/restartedAt": utc_now(),
                        "self-healer/reason": reason[:250],
                    }
                }
            }
        }
    }
    resp = k8s_request(
        "PATCH",
        f"/apis/apps/v1/namespaces/{TARGET_NAMESPACE}/deployments/{deployment}",
        json=patch,
        headers={"Content-Type": "application/strategic-merge-patch+json"},
    )
    resp.raise_for_status()


def wait_rollout(deployment, started):
    """Acompanha o rollout até os pods novos ficarem prontos (kubectl rollout status)."""
    deadline = time.time() + ROLLOUT_TIMEOUT_SECONDS
    while time.time() < deadline:
        time.sleep(3)
        try:
            resp = k8s_request(
                "GET", f"/apis/apps/v1/namespaces/{TARGET_NAMESPACE}/deployments/{deployment}"
            )
            resp.raise_for_status()
            d = resp.json()
            wanted = d["spec"].get("replicas", 1)
            st = d.get("status", {})
            done = (
                st.get("observedGeneration", 0) >= d["metadata"].get("generation", 0)
                and st.get("updatedReplicas", 0) == wanted
                and st.get("availableReplicas", 0) == wanted
                and st.get("replicas", 0) == wanted
            )
            if done:
                secs = int(time.time() - started)
                log.info("ROLLOUT CONCLUÍDO: deployment/%s com %s/%s pods novos e prontos em %ss",
                         deployment, wanted, wanted, secs)
                notify_discord(
                    "✅ Rollout concluído",
                    f"`deployment/{deployment}` com **{wanted}/{wanted}** pods novos e prontos em **{secs}s**.",
                    0x2ECC71,
                )
                return
        except Exception as e:  # noqa: BLE001 - segue tentando até o prazo
            log.warning("falha ao consultar o rollout de %s: %s", deployment, e)
    log.error("ROLLOUT NÃO CONCLUIU em %ss: deployment/%s", ROLLOUT_TIMEOUT_SECONDS, deployment)
    notify_discord(
        "⚠️ Rollout não concluiu no prazo",
        f"`deployment/{deployment}` não ficou pronto em {ROLLOUT_TIMEOUT_SECONDS}s. "
        "A auto-correção não resolveu: precisa de intervenção humana.",
        0xE67E22,
    )


def notify_discord(title, description, color, fields=None):
    if not DISCORD_WEBHOOK_URL:
        return
    embed = {
        "title": title,
        "description": description,
        "color": color,
        "timestamp": utc_now(),
        "footer": {"text": "self-healer · Runbook Automation · ToggleMaster"},
    }
    if fields:
        embed["fields"] = fields
    try:
        requests.post(
            DISCORD_WEBHOOK_URL,
            json={"username": "self-healer", "embeds": [embed]},
            timeout=10,
        ).raise_for_status()
    except Exception as e:  # noqa: BLE001 - notificação não pode derrubar o runbook
        log.warning("falha ao avisar no Discord: %s", e)


def pagerduty_change_event(summary, details):
    """Registra a ação como 'change event' no PagerDuty.

    Aparece na linha do tempo do serviço, ao lado do incidente: quem abrir o
    incidente vê que a automação já agiu, e quando.
    """
    if not PAGERDUTY_ROUTING_KEY:
        return
    try:
        requests.post(
            "https://events.pagerduty.com/v2/change/enqueue",
            json={
                "routing_key": PAGERDUTY_ROUTING_KEY,
                "payload": {
                    "summary": summary[:1024],
                    "timestamp": utc_now(),
                    "source": "self-healer",
                    "custom_details": details,
                },
            },
            timeout=10,
        ).raise_for_status()
    except Exception as e:  # noqa: BLE001
        log.warning("falha ao registrar change event no PagerDuty: %s", e)


def handle_alert(alert):
    labels = alert.get("labels", {})
    alertname = labels.get("alertname", "sem-nome")
    deployment = labels.get("deployment", "")
    action = labels.get(ACTION_LABEL, "")
    value = alert.get("valueString") or str(alert.get("values", ""))

    if alert.get("status") != "firing":
        return {"alert": alertname, "result": "ignorado (não está firing)"}
    if action != ACTION_ROLLOUT_RESTART:
        return {"alert": alertname, "result": f"ignorado (sem rótulo {ACTION_LABEL}={ACTION_ROLLOUT_RESTART})"}
    if deployment not in ALLOWED_DEPLOYMENTS:
        log.warning("RECUSADO: deployment '%s' fora da allowlist (alerta %s)", deployment, alertname)
        return {"alert": alertname, "result": f"recusado: '{deployment}' fora da allowlist"}

    now = time.time()
    with _lock:
        last = _last_restart.get(deployment, 0)
        if now - last < COOLDOWN_SECONDS:
            wait = int(COOLDOWN_SECONDS - (now - last))
            log.info("COOLDOWN: deployment/%s reiniciado há pouco, próximo restart liberado em %ss",
                     deployment, wait)
            return {"alert": alertname, "result": f"cooldown ({wait}s restantes)"}
        _last_restart[deployment] = now

    command = f"kubectl rollout restart deployment/{deployment} -n {TARGET_NAMESPACE}"
    reason = f"alerta {alertname} ({value})"
    if DRY_RUN:
        log.info("DRY_RUN: executaria '%s' por causa do %s", command, reason)
        return {"alert": alertname, "result": f"dry-run: {command}"}

    log.info("RUNBOOK INICIADO: %s | motivo: %s", command, reason)
    try:
        rollout_restart(deployment, reason)
    except Exception as e:  # noqa: BLE001
        with _lock:
            _last_restart.pop(deployment, None)  # falhou: libera nova tentativa
        log.error("RUNBOOK FALHOU: %s | erro: %s", command, e)
        notify_discord("❌ Self-healing falhou", f"`{command}`\nErro: {e}", 0xE74C3C)
        return {"alert": alertname, "result": f"falhou: {e}"}

    log.info("RUNBOOK EXECUTADO: rollout restart disparado em deployment/%s", deployment)
    notify_discord(
        "🤖 Self-healing executado",
        f"O alerta **{alertname}** disparou e a automação reagiu sozinha:\n`{command}`",
        0x3498DB,
        fields=[
            {"name": "Deployment", "value": deployment, "inline": True},
            {"name": "Namespace", "value": TARGET_NAMESPACE, "inline": True},
            {"name": "Valor do alerta", "value": (value or "-")[:1000], "inline": False},
        ],
    )
    pagerduty_change_event(
        f"self-healer: rollout restart em deployment/{deployment} ({alertname})",
        {"command": command, "alert": alertname, "value": value},
    )
    threading.Thread(target=wait_rollout, args=(deployment, now), daemon=True).start()
    return {"alert": alertname, "result": f"executado: {command}"}


@app.route("/health")
def health():
    return jsonify({"status": "ok", "dry_run": DRY_RUN})


@app.route("/webhook", methods=["POST"])
def webhook():
    # O Grafana manda "Authorization: Bearer <token>" (configurado no contact point).
    sent = request.headers.get("Authorization", "").removeprefix("Bearer ").strip()
    if not hmac.compare_digest(sent, TOKEN):
        log.warning("webhook recusado: token ausente ou inválido (origem %s)", request.remote_addr)
        return jsonify({"error": "não autorizado"}), 401

    payload = request.get_json(silent=True) or {}
    alerts = payload.get("alerts", [])
    log.info("webhook recebido: status=%s alertas=%d", payload.get("status"), len(alerts))
    results = [handle_alert(a) for a in alerts]
    return jsonify({"results": results})


if __name__ == "__main__":
    app.run(host="0.0.0.0", port=int(os.getenv("PORT", "8080")))  # nosec B104 - roda dentro do pod
