# Monitoring

This document covers the observability stack for the OTP service: Prometheus metrics, Grafana dashboards, alerting rules, and log aggregation.

---

## Overview

| Layer | Tool | Purpose |
|---|---|---|
| **Metrics** | Prometheus | Time-series counters, gauges, histograms |
| **Dashboards** | Grafana | Visual monitoring and anomaly detection |
| **Logs** | Go `slog` (structured JSON) → stdout → Docker log driver | Searchable logs |
| **Alerts** | Prometheus Alertmanager | Notify on anomalies |
| **Health check** | `/health` endpoint | Uptime monitoring (UptimeRobot etc.) |

---

## Prometheus Metrics

The OTP service exposes a Prometheus endpoint at `GET /metrics` (internal only — not exposed publicly via Nginx).

### Application Metrics

#### `otp_sends_total` — Counter

Total number of OTP send requests.

| Label | Values | Description |
|---|---|---|
| `namespace` | `app-a`, `app-b`, ... | Which app sent the request |
| `channel` | `sms`, `email` | Delivery channel |
| `status` | `sent`, `rate_limited`, `delivery_failed` | Outcome |

**Alert:** Spike in `status=delivery_failed` → SMS/email provider is down.

---

#### `otp_verifications_total` — Counter

Total number of OTP verify requests.

| Label | Values | Description |
|---|---|---|
| `namespace` | `app-a`, ... | Which app |
| `channel` | `sms`, `email` | Channel used |
| `result` | `valid`, `invalid`, `expired`, `max_attempts`, `not_found` | Verification outcome |

**Alert:** High `result=max_attempts` → possible brute-force attempt.

---

#### `otp_delivery_duration_seconds` — Histogram

Time taken to deliver the OTP via provider (email/SMS send latency).

| Label | Values |
|---|---|
| `namespace` | App name |
| `channel` | `sms`, `email` |
| `provider` | `fast2sms`, `msg91`, `smtp-zoho`, ... |

**Alert:** `p99 > 5s` → provider is degraded.

---

#### `otp_active_tokens` — Gauge

Approximate number of currently live (not expired/verified) OTP tokens in Redis.

> **Implementation note:** Update via a background ticker using non-blocking Redis `SCAN` (every 60s) — **never** run `KEYS otp:token:*` inside the `/metrics` handler.

| Label | Values |
|---|---|
| `namespace` | App name |

---

#### `otp_rate_limit_hits_total` — Counter

Number of requests rejected by the rate limiter.

| Label | Values |
|---|---|
| `namespace` | App name |
| `channel` | Delivery channel |

**Alert:** Sustained spike → possible OTP flooding / SMS pumping attack.

---

### Infrastructure Metrics

Collected by `node_exporter` (optional add-on):

| Metric | Alert Threshold |
|---|---|
| `node_cpu_seconds_total` | > 90% for 5 min |
| `node_memory_MemAvailable_bytes` | < 100 MB |
| `node_filesystem_avail_bytes` | < 1 GB |

Redis metrics via `redis_exporter`:

| Metric | Alert Threshold |
|---|---|
| `redis_connected_clients` | > 90% of `maxclients` |
| `redis_memory_used_bytes` | > 80% of `maxmemory` |
| `redis_keyspace_misses_total` | Sudden spike |

---

## Prometheus Configuration

**`config/prometheus.yml`:**

```yaml
global:
  scrape_interval: 15s
  evaluation_interval: 15s

rule_files:
  - "alerts.yml"

alerting:
  alertmanagers:
    - static_configs:
        - targets: ["localhost:9093"]

scrape_configs:
  - job_name: "otp-service"
    static_configs:
      - targets: ["otp-service:9090"]
    metrics_path: /metrics

  - job_name: "redis"
    static_configs:
      - targets: ["redis-exporter:9121"]

  - job_name: "postgres"
    static_configs:
      - targets: ["postgres-exporter:9187"]
```

---

## Alert Rules

**`config/alerts.yml`:**

```yaml
groups:
  - name: otp-service
    rules:

      - alert: HighDeliveryFailureRate
        expr: |
          sum by (namespace, channel) (rate(otp_sends_total{status="delivery_failed"}[5m])) /
          sum by (namespace, channel) (rate(otp_sends_total[5m])) > 0.1
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "OTP delivery failure rate > 10%"
          description: "More than 10% of OTPs are failing to deliver in the last 5 minutes."

      - alert: OTPRateLimitSpike
        expr: rate(otp_rate_limit_hits_total[5m]) > 10
        for: 1m
        labels:
          severity: warning
        annotations:
          summary: "High OTP rate limit hits — possible flooding attack"

      - alert: BruteForceDetected
        expr: rate(otp_verifications_total{result="max_attempts"}[5m]) > 5
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "Possible OTP brute-force attack detected"

      - alert: RedisDown
        expr: up{job="redis"} == 0
        for: 30s
        labels:
          severity: critical
        annotations:
          summary: "Redis is unreachable — OTP service cannot function"

      - alert: SlowSMSDelivery
        expr: histogram_quantile(0.99, rate(otp_delivery_duration_seconds_bucket{channel="sms"}[5m])) > 5
        for: 3m
        labels:
          severity: warning
        annotations:
          summary: "SMS delivery p99 > 5 seconds — provider may be degraded"
```

---

## Grafana Dashboard

A pre-built Grafana dashboard JSON is included at `config/grafana-dashboard.json`.

**Panels:**

| Panel | Type | Query |
|---|---|---|
| OTP Sends / min | Time series | `rate(otp_sends_total[1m])` |
| OTP Verify Success Rate | Stat (%) | Verified / (Sent in window) |
| Delivery Failure Rate | Time series | `rate(otp_sends_total{status="delivery_failed"}[5m])` |
| Delivery Latency p50/p99 | Time series | histogram_quantile over `otp_delivery_duration_seconds` |
| Rate Limit Hits | Time series | `rate(otp_rate_limit_hits_total[1m])` |
| Active Tokens | Gauge | `otp_active_tokens` |
| Brute Force Attempts | Time series | `rate(otp_verifications_total{result="max_attempts"}[5m])` |
| Redis Memory Usage | Gauge | `redis_memory_used_bytes` |
| PostgreSQL Active Connections | Gauge | `pg_stat_activity_count` |

**Import the dashboard:**
1. Open Grafana → Dashboards → Import
2. Upload `config/grafana-dashboard.json`
3. Select your Prometheus data source

---

## Log Format & PII Redaction

The service uses structured JSON logging via Go's standard library `log/slog` with a custom `ReplaceAttr` redactor:
- **Never logged:** Raw OTP codes, app secrets, `Authorization` headers, `AUDIT_PEPPER`, `API_KEY_PEPPER`
- **Masked in logs:** Identifiers are masked (`+91******3210` or `u***@domain.com`) in `info`/`warn` logs
- **Panic recovery:** HTTP middleware catches any `panic()`, logs stack trace + `requestId` at `error` level, and returns `500` without crashing the server

Every log line is a JSON object:

```json
{
  "time": "2026-11-26T17:00:00.000Z",
  "level": "info",
  "msg": "otp.sent",
  "namespace": "app-a",
  "otpId": "otp_8f3k2m9xABC",
  "channel": "sms",
  "purpose": "login",
  "provider": "fast2sms",
  "providerMsgId": "req_xyz123",
  "durationMs": 342
}
```

**Log levels:**

| Level | Used For |
|---|---|
| `debug` | Request/response detail (dev only) |
| `info` | OTP send, verify, resend events |
| `warn` | Rate limit hits, provider retries |
| `error` | Delivery failures, DB errors, Redis errors |

---

## Alertmanager Setup (Telegram / Slack / Email)

Prometheus fires alerts to Alertmanager (`config/alertmanager.yml`), which routes them to your phone in seconds:

```yaml
# config/alertmanager.yml
route:
  receiver: telegram-ops
  group_wait: 15s
  group_interval: 5m
  repeat_interval: 2h

receivers:
  - name: telegram-ops
    telegram_configs:
      - bot_token: "${TELEGRAM_BOT_TOKEN}"
        chat_id: ${TELEGRAM_CHAT_ID}
        parse_mode: "HTML"
        message: |
          <b>[{{ .Status | toUpper }}] {{ .CommonLabels.alertname }}</b>
          {{ range .Alerts }}{{ .Annotations.summary }}{{ end }}
```

> **Lean Phase 1 Alternative (No Prometheus):** On `error`-level events (e.g. SMS provider down 3x in a row, Redis disconnect), the Go service can also send a rate-limited webhook directly to Telegram/Slack, paired with **UptimeRobot** pinging `/health` every 5 minutes.

---

## Uptime Monitoring

Use a free external uptime monitor (UptimeRobot, BetterUptime) to ping the `/health` endpoint every 60 seconds:

```
URL: https://otp.yourdomain.com/health
Method: GET
Expected status: 200
Expected body contains: "ok"
Alert: Email / Telegram / Slack on downtime
```

---

## Key Metrics to Watch Daily

| Metric | Healthy | Action if Unhealthy |
|---|---|---|
| OTP delivery success rate | > 95% | Check provider dashboard / credits |
| Verify success rate | > 70% | High if users are testing; investigate if < 50% |
| Rate limit hits | < 5/min | Spike = flooding; check source IP via Nginx logs |
| SMS delivery p99 latency | < 3s | Spike = provider degraded; switch provider |
| Redis memory | < 80% | Increase `maxmemory` or check for leaks |
| Disk space | < 80% used | Postgres audit log growing; set up retention/archive |
