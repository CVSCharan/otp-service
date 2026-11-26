# Deployment Guide

This guide covers deploying the OTP service on a Linux VPS (Ubuntu 22.04) using Docker Compose, with Nginx as the reverse proxy and Let's Encrypt for TLS.

---

## Prerequisites

| Requirement | Version | Notes |
|---|---|---|
| Docker | 24.0+ | `curl -fsSL https://get.docker.com \| sh` |
| Docker Compose | v2.20+ | Included with Docker Desktop; `apt install docker-compose-plugin` on Linux |
| Domain | — | A domain/subdomain pointing to your server IP (e.g. `otp.yourdomain.com`) |
| Linux VPS | Ubuntu 22.04 | Minimum 1 vCPU, 1 GB RAM (\$5–\$10/month on Hetzner/DigitalOcean) |

---

## Project Layout for Deployment

```
/opt/otp-service/
├── docker-compose.yml
├── .env                      # Secrets (not committed to git)
├── config/
│   └── config.toml
├── nginx/
│   ├── nginx.conf
│   └── ssl/
│       ├── fullchain.pem     # Let's Encrypt cert
│       └── privkey.pem
├── data/
│   ├── redis/                # Redis persistence volume
│   └── postgres/             # PostgreSQL data volume
└── logs/
```

---

## Step 1 — Docker Compose

**`docker-compose.yml`:**

```yaml
version: "3.9"

services:

  otp-service:
    image: ghcr.io/your-org/otp-service:latest
    # Or build locally:
    # build:
    #   context: .
    #   dockerfile: docker/Dockerfile
    container_name: otp-service
    restart: unless-stopped
    depends_on:
      redis:
        condition: service_healthy
      postgres:
        condition: service_healthy
    ports:
      - "127.0.0.1:3000:3000"    # Bind to localhost only — Nginx proxies externally
    env_file:
      - .env
    volumes:
      - ./config:/app/config:ro
    logging:
      driver: "json-file"
      options:
        max-size: "10m"
        max-file: "3"
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:3000/health"]
      interval: 30s
      timeout: 10s
      retries: 3
      start_period: 20s

  redis:
    image: redis:7-alpine
    container_name: otp-redis
    restart: unless-stopped
    command: >
      redis-server
      --requirepass ${REDIS_PASSWORD}
      --save 900 1
      --save 300 10
      --appendonly no
      --maxmemory 256mb
      --maxmemory-policy allkeys-lru
    volumes:
      - ./data/redis:/data
    ports:
      - "127.0.0.1:6379:6379"    # Localhost only
    healthcheck:
      test: ["CMD", "redis-cli", "-a", "${REDIS_PASSWORD}", "ping"]
      interval: 10s
      timeout: 5s
      retries: 5

  postgres:
    image: postgres:16-alpine
    container_name: otp-postgres
    restart: unless-stopped
    environment:
      POSTGRES_USER: ${POSTGRES_USER:-otpuser}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: ${POSTGRES_DB:-otpservice}
    volumes:
      - ./data/postgres:/var/lib/postgresql/data
    ports:
      - "127.0.0.1:5432:5432"    # Localhost only
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U ${POSTGRES_USER:-otpuser} -d ${POSTGRES_DB:-otpservice}"]
      interval: 10s
      timeout: 5s
      retries: 5

  # Optional: Prometheus + Grafana for monitoring
  prometheus:
    image: prom/prometheus:latest
    container_name: otp-prometheus
    restart: unless-stopped
    volumes:
      - ./config/prometheus.yml:/etc/prometheus/prometheus.yml:ro
    ports:
      - "127.0.0.1:9090:9090"
    profiles: ["monitoring"]

  grafana:
    image: grafana/grafana-oss:latest
    container_name: otp-grafana
    restart: unless-stopped
    ports:
      - "127.0.0.1:3001:3000"
    volumes:
      - ./data/grafana:/var/lib/grafana
    profiles: ["monitoring"]
```

---

## Step 2 — Nginx Configuration

Install Nginx on the host (outside Docker):

```bash
sudo apt install nginx -y
```

**`/etc/nginx/sites-available/otp-service`:**

```nginx
# Edge rate limiting (must be in http {} context — outside server {})
limit_req_zone $binary_remote_addr zone=otp_api:10m rate=20r/m;

# Redirect HTTP → HTTPS
server {
    listen 80;
    server_name otp.yourdomain.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    http2 on;
    server_name otp.yourdomain.com;

    # TLS (Let's Encrypt)
    ssl_certificate     /etc/letsencrypt/live/otp.yourdomain.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/otp.yourdomain.com/privkey.pem;
    include             /etc/letsencrypt/options-ssl-nginx.conf;
    ssl_dhparam         /etc/letsencrypt/ssl-dhparams.pem;

    # Security headers
    add_header Strict-Transport-Security "max-age=63072000; includeSubDomains" always;
    add_header X-Frame-Options DENY always;
    add_header X-Content-Type-Options nosniff always;
    add_header X-XSS-Protection "1; mode=block" always;
    add_header Referrer-Policy no-referrer always;

    # Proxy to OTP service
    location /api/ {
        limit_req zone=otp_api burst=10 nodelay;
        proxy_pass         http://127.0.0.1:3000;
        proxy_set_header   Host              $host;
        proxy_set_header   X-Real-IP         $remote_addr;
        proxy_set_header   X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header   X-Forwarded-Proto $scheme;
        proxy_read_timeout 30s;
        proxy_send_timeout 30s;
    }

    # Health endpoint (no auth required)
    location /health {
        proxy_pass http://127.0.0.1:3000/health;
    }

    # Block /metrics from public access
    location /metrics {
        return 403;
    }

    # Block everything else
    location / {
        return 404;
    }
}
```

Enable and test:

```bash
sudo ln -s /etc/nginx/sites-available/otp-service /etc/nginx/sites-enabled/
sudo nginx -t
sudo systemctl reload nginx
```

---

## Step 3 — TLS Certificate (Let's Encrypt)

```bash
sudo apt install certbot python3-certbot-nginx -y
sudo certbot --nginx -d otp.yourdomain.com
# Follow prompts; certbot auto-renews via cron
```

Verify auto-renewal:
```bash
sudo certbot renew --dry-run
```

---

## Step 4 — Start the Stack

```bash
cd /opt/otp-service

# Copy and fill in secrets
cp .env.example .env
nano .env

# Start core services
docker compose up -d

# Check health
docker compose ps
curl https://otp.yourdomain.com/health
```

**Expected health response:**
```json
{ "status": "ok", "redis": "connected", "db": "connected", "uptime": 42 }
```

---

## Step 5 — Start Monitoring (Optional)

```bash
docker compose --profile monitoring up -d

# Grafana available at http://localhost:3001 (SSH tunnel to access)
# Default Grafana credentials: admin / admin (change immediately)
```

---

## Updating the Service

```bash
cd /opt/otp-service

# Pull latest image
docker compose pull otp-service

# Rolling restart (zero downtime if behind load balancer; brief downtime for single instance)
docker compose up -d --no-deps otp-service

# Verify health
curl https://otp.yourdomain.com/health
```

---

## Backups

### PostgreSQL Backup

```bash
# Daily backup (add to cron)
docker exec otp-postgres \
  pg_dump -U otpuser otpservice | gzip > /backups/otpservice_$(date +%Y%m%d).sql.gz

# Restore
gunzip -c /backups/otpservice_20260101.sql.gz | \
  docker exec -i otp-postgres psql -U otpuser otpservice
```

**Cron entry (`crontab -e`):**
```
0 2 * * * docker exec otp-postgres pg_dump -U otpuser otpservice | gzip > /backups/otpservice_$(date +\%Y\%m\%d).sql.gz
```

### Redis Backup

Redis is configured to do RDB snapshots. The snapshot file is at `./data/redis/dump.rdb`. Back up this file along with PostgreSQL.

---

## Resource Sizing

| Component | Minimum | Recommended |
|---|---|---|
| OTP Service (Go) | 64 MB RAM, 0.1 vCPU | 128 MB RAM, 0.5 vCPU |
| Redis | 64 MB RAM | 256 MB RAM |
| PostgreSQL | 128 MB RAM | 512 MB RAM |
| **Total VPS** | **1 vCPU, 1 GB RAM** | **2 vCPU, 2 GB RAM** |

A **\$5/month Hetzner CX22** or **\$6/month DigitalOcean Basic** handles 100k OTPs/day comfortably.

---

## Firewall (UFW)

```bash
sudo ufw allow 22/tcp    # SSH
sudo ufw allow 80/tcp    # HTTP (redirects to HTTPS)
sudo ufw allow 443/tcp   # HTTPS
sudo ufw enable

# All other ports (3000, 5432, 6379, 9090) are bound to 127.0.0.1 — not reachable externally
```
