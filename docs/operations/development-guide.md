# Development Guide

This guide covers setting up the local development environment, running tests, and contributing to the OTP service.

---

## Prerequisites

| Tool | Version | Install |
|---|---|---|
| Go | 1.22+ | https://go.dev/dl |
| Docker Desktop | 24.0+ | https://www.docker.com/products/docker-desktop |
| `make` | — | Pre-installed on macOS/Linux |
| `migrate` CLI | latest | `go install github.com/golang-migrate/migrate/v4/cmd/migrate@latest` |
| `golangci-lint` | 1.58+ | `brew install golangci-lint` |

---

## First-Time Setup

```bash
# 1. Clone the repository (our fork)
git clone https://github.com/your-org/otp-service.git
cd otp-service

# 2. Install Go dependencies
go mod download

# 3. Start infrastructure (Redis + Postgres) locally
docker compose -f docker/docker-compose.dev.yml up -d

# 4. Copy and fill in local config
cp config/config.sample.toml config/config.toml
cp .env.example .env.local
# Edit config/config.toml — set SMS provider to "mock" for local dev

# 5. Run database migrations
make migrate-up

# 6. Seed initial app credentials for local dev
make seed

# 7. Run the service
make run
```

The service starts at `http://localhost:3000`.

---

## Makefile Targets

```bash
make run           # Run the service (hot-reload with air)
make build         # Build the Go binary
make test          # Run all tests
make test-unit     # Run unit tests only
make test-int      # Run integration tests (requires Docker infra)
make lint          # Run golangci-lint
make fmt           # Format code with gofmt + goimports
make migrate-up    # Apply all pending migrations
make migrate-down  # Roll back last migration
make seed          # Seed test app credentials
make clean         # Remove build artifacts
make docker-build  # Build Docker image
make docker-push   # Push image to registry
```

---

## Development Compose File

**`docker/docker-compose.dev.yml`** — spins up only Redis and PostgreSQL, not the Go service (you run that locally with hot-reload):

```yaml
version: "3.9"
services:
  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"
    command: redis-server --requirepass devpassword

  postgres:
    image: postgres:16-alpine
    ports:
      - "5432:5432"
    environment:
      POSTGRES_USER: otpuser
      POSTGRES_PASSWORD: devpassword
      POSTGRES_DB: otpservice
```

---

## Hot Reload with `air`

```bash
go install github.com/cosmtrek/air@latest
air   # Watches for file changes and auto-restarts
```

Air config is in `.air.toml` at the project root.

---

## Local Config (`config/config.toml`)

For local development, use the mock SMS provider so you don't burn real SMS credits:

```toml
[sms]
provider = "mock"   # Logs OTP to stdout instead of sending

[server]
log_level = "debug"

[[apps]]
namespace = "test-app"
secret    = "dev-secret-do-not-use-in-prod"
name      = "Local Test App"
channels  = ["sms", "email"]
```

With the mock provider, the OTP code is printed to the terminal:
```
[MOCK SMS] To: +919876543210 | OTP: 482917 | Purpose: login
```

---

## Running Tests

```bash
# All tests
make test

# Unit tests only (no external deps)
make test-unit

# Integration tests (requires running Redis + Postgres)
make test-int

# A specific package
go test ./internal/providers/sms/fast2sms/... -v

# With coverage
go test ./... -coverprofile=coverage.out
go tool cover -html=coverage.out
```

### Test Structure

```
internal/
├── otp/
│   ├── service_test.go     # Unit tests (mocked deps)
│   └── service_int_test.go # Integration tests (real Redis)
├── providers/
│   └── sms/
│       └── mock/           # Mock provider for tests
└── store/
    └── redis/
        └── store_test.go   # Redis store integration tests
```

---

## Making a Quick API Test Call

```bash
# Start the service, then:
CREDS=$(echo -n 'test-app:dev-secret-do-not-use-in-prod' | base64)

# Send OTP
curl -s -X POST http://localhost:3000/api/v1/otp/send \
  -H "Authorization: Basic $CREDS" \
  -H "Content-Type: application/json" \
  -d '{"identifier":"+919876543210","channel":"sms","purpose":"login"}' | jq .

# Copy the otpId and OTP from terminal output, then verify:
curl -s -X POST http://localhost:3000/api/v1/otp/verify \
  -H "Authorization: Basic $CREDS" \
  -H "Content-Type: application/json" \
  -d '{"otpId":"otp_xxx","otp":"482917"}' | jq .
```

---

## Code Style & Conventions

| Aspect | Convention |
|---|---|
| Formatting | `gofmt` + `goimports` (run `make fmt`) |
| Linting | `golangci-lint` (run `make lint`) |
| Error handling | Explicit `if err != nil` — no panics in HTTP handlers |
| Logging | Use `slog` (structured logging) — no `fmt.Println` |
| Context | Always pass `context.Context` as first argument |
| Config | Access via injected `*config.Config` — no `os.Getenv` in business logic |
| Tests | Table-driven tests preferred; use `testify/assert` |

---

## Git Hooks (`lefthook`) & CI/CD

> **Note:** Husky is for Node.js. For Go, we use **`lefthook`** (a fast, single-binary Go git-hook manager) + **`gitleaks`** + **`govulncheck`**.

**Install locally:**
```bash
brew install lefthook gitleaks golangci-lint
go install golang.org/x/vuln/cmd/govulncheck@latest
lefthook install
```

**`lefthook.yml`:**
```yaml
pre-commit:
  parallel: true
  commands:
    fmt:
      glob: "*.go"
      run: gofmt -l {staged_files}
    lint:
      glob: "*.go"
      run: golangci-lint run --new-from-rev=HEAD
    secrets:
      run: gitleaks protect --staged --redact

pre-push:
  parallel: true
  commands:
    test-race:
      run: go test -race ./...
    vuln:
      run: govulncheck ./...
```

**GitHub Actions CI (`.github/workflows/ci.yml`):**
- Runs `gofmt`, `golangci-lint`, `go test -race ./...`, `govulncheck ./...`, and `docker build` on every PR.

---

## Branch & PR Workflow

```
main            → Production-ready code; deploys automatically
develop         → Integration branch for features
feature/xxx     → Feature branches; PR → develop
fix/xxx         → Bug fix branches; PR → develop
hotfix/xxx      → Critical fixes; PR → main + develop
```

**PR checklist:**
- [ ] `make lint` passes
- [ ] `make test` passes
- [ ] New code has unit tests
- [ ] Config changes are documented in [`configuration.md`](./configuration.md)
- [ ] API changes are documented in [`api-reference.md`](./api-reference.md)

---

## Adding a New SMS Provider (Step-by-Step)

1. Create `internal/providers/sms/yourprovider/provider.go`
2. Implement the `Provider` interface (see [`delivery-adapters.md`](./delivery-adapters.md))
3. Register in `internal/providers/factory.go`
4. Add config keys to `config/config.sample.toml`
5. Document in [`delivery-adapters.md`](./delivery-adapters.md) and [`configuration.md`](./configuration.md)
6. Write a unit test using the mock HTTP server pattern:

```go
func TestFast2SMS_Send(t *testing.T) {
    // Set up a fake HTTP server
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(200)
        w.Write([]byte(`{"return":true,"request_id":"abc123"}`))
    }))
    defer srv.Close()

    p := fast2sms.NewWithBaseURL(srv.URL, "test-api-key", "OTPSVC", "dlt", "tmpl-id")
    msgID, err := p.Send(context.Background(), providers.Message{
        To: "+919876543210", OTPCode: "123456", Purpose: "login",
    })
    assert.NoError(t, err)
    assert.Equal(t, "abc123", msgID)
}
```
