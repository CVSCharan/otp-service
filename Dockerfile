# Stage 1: Build shadcn/ui React Admin SPA
FROM node:22-alpine AS ui-builder
WORKDIR /ui
COPY web/package.json ./
RUN npm install
COPY web/ ./
RUN npm run build

# Stage 2: Build Go binary with embedded UI
FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=ui-builder /ui/dist ./web/dist
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/otpgateway ./cmd/otpgateway

# Stage 3: Minimal non-root runtime
FROM alpine:3.21
RUN apk add --no-cache ca-certificates wget && \
    adduser -D -u 10001 otpuser

WORKDIR /app
COPY --from=builder /out/otpgateway /app/otpgateway
COPY config.sample.toml /app/config.toml
COPY static/ /app/static/

USER otpuser
EXPOSE 3000 9090

ENTRYPOINT ["/app/otpgateway"]
CMD ["--config", "/app/config.toml"]
