FROM node:24.14.0-bookworm-slim AS frontend

WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/index.html frontend/tsconfig.json frontend/vite.config.ts frontend/vite.snapshot.ts frontend/verify-bundle.mjs ./
COPY assets/js/echarts.min.js /src/assets/js/
COPY assets/world.json /src/assets/
COPY frontend/src/ ./src/
COPY frontend/public/ ./public/
RUN npm run build

FROM golang:1.27.3-bookworm AS builder

RUN apt-get update && apt-get install -y --no-install-recommends \
  make \
  gcc \
  g++ \
  libc6-dev \
  && rm -rf /var/lib/apt/lists/*

WORKDIR /src

# Отдельный слой для зависимостей.
# Пересоберётся только при изменении go.mod/go.sum.
COPY go.mod go.sum ./

RUN go mod download

# Теперь исходники
COPY assets/ ./assets/
COPY cmd/ ./cmd/
COPY api/ ./api/
COPY internal/ ./internal/
COPY --from=frontend /src/internal/web/dist/site ./internal/web/dist/site
COPY --from=frontend /src/internal/export/snapshot/dist/build ./internal/export/snapshot/dist/build

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_TIME

RUN BUILD_TIME=${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)} && \
  mkdir -p /out && \
  CGO_ENABLED=1 \
  GOOS=linux \
  GOARCH=amd64 \
  go build \
  -ldflags "\
  -linkmode external \
  -extldflags '-static' \
  -s -w \
  -X main.Version=${VERSION} \
  -X main.Commit=${COMMIT} \
  -X main.BuildTime=${BUILD_TIME}" \
  -o /out/prism \
  ./cmd/prism
