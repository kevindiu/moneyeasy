# Stage 1: Build React + Vite PWA (arch-independent, runs natively on build host)
FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# Stage 2: Cross-compile Go binary (pure Go SQLite, CGO_ENABLED=0)
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH
ARG APP_VERSION=dev
ARG GIT_COMMIT=
ARG BUILD_DATE=
ENV GOTOOLCHAIN=auto
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -ldflags="-s -w -X github.com/kevindiu/moneyeasy/internal/version.Version=${APP_VERSION} -X github.com/kevindiu/moneyeasy/internal/version.Commit=${GIT_COMMIT} -X github.com/kevindiu/moneyeasy/internal/version.BuildDate=${BUILD_DATE}" \
    -o /moneyeasy ./cmd/server

# Stage 3: Minimal non-root runtime
FROM alpine:3.21
LABEL org.opencontainers.image.source="https://github.com/kevindiu/moneyeasy"
RUN apk add --no-cache ca-certificates tzdata wget \
    && adduser -D -u 10001 appuser \
    && mkdir -p /data \
    && chown -R appuser:appuser /data
WORKDIR /app
COPY --from=go-builder /moneyeasy /app/moneyeasy
COPY --from=web-builder /app/web/dist /app/web/dist

ENV PORT=8080 \
    DB_PATH=/data/moneyeasy.db \
    STATIC_DIR=/app/web/dist

VOLUME ["/data"]
EXPOSE 8080
USER appuser

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/api/v1/health || exit 1

CMD ["/app/moneyeasy"]
