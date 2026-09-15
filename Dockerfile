# syntax=docker/dockerfile:1

# ---- Stage 1: Build ----
FROM golang:1.27-alpine AS builder
RUN apk add --no-cache git ca-certificates
WORKDIR /app

# Cache deps separately from source for faster rebuilds
COPY go.mod go.sum ./
RUN go mod download

# Pin goose to a specific version instead of @latest so builds are
# reproducible and you don't get surprise breakage on a redeploy.
RUN go install github.com/pressly/goose/v3/cmd/goose@v3.22.1

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

# ---- Stage 2: Runtime ----
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata curl && \
    addgroup -S app && adduser -S app -G app
WORKDIR /app

COPY --from=builder /server ./server
COPY --from=builder /go/bin/goose /usr/local/bin/goose
COPY --from=builder /app/internal/adapters/postgresql/migrations ./migrations

RUN chmod +x ./server /usr/local/bin/goose && chown -R app:app /app
USER app

ENV GOOSE_DRIVER=postgres
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD curl -f http://localhost:8080/healthz || exit 1

# Fail fast and loud if DATABASE_URL is missing, instead of letting goose
# silently fall back to a local socket connection.
CMD ["sh", "-c", "\
    : \"${DATABASE_URL:?DATABASE_URL is required}\" && \
    GOOSE_DBSTRING=\"$DATABASE_URL\" goose -dir ./migrations up && \
    exec ./server \
"]
