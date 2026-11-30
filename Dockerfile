FROM node:22-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
COPY web/patches/ patches/
RUN corepack enable && pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM golang:1.27.3-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
COPY agent/go.mod agent/go.sum ./agent/
RUN go mod download
COPY agent/ agent/
COPY cmd/ cmd/
COPY config/ config/
COPY internal/ internal/
COPY --from=web /src/web/dist/ internal/webfs/dist/
RUN CGO_ENABLED=0 go build -tags embedweb -trimpath -ldflags="-s -w" -o /out/ ./cmd/denova ./cmd/denova-updater

FROM node:22-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl git ripgrep \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=backend /out/ ./
COPY skills/ skills/
COPY config.toml CHANGELOG.md LICENSE ./
RUN mkdir -p /data /app/log /app/tools /workspace && ln -s /usr/bin/rg /app/tools/rg
ENV DENOVA_DIR=/data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s \
    CMD curl -fsS http://127.0.0.1:8080/api/auth/status > /dev/null || exit 1
ENTRYPOINT ["/app/denova"]
CMD ["--no-open", "--port", "8080", "--configure-remote-access"]
