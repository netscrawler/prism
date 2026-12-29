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

# Stage 1: Builder
FROM golang:1.27.3-bookworm AS builder

# Установка зависимостей сборки
RUN apt-get update && apt-get install -y --no-install-recommends \
    make \
    gcc \
    g++ \
    libc6-dev \
    musl-tools \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src

# Кэшируем зависимости Go
COPY go.mod go.sum ./
RUN go mod download

# Копируем остальные исходники
COPY assets/ ./assets/
COPY cmd/ ./cmd/
COPY api/ ./api/
COPY internal/ ./internal/
COPY --from=frontend /src/internal/web/dist/site ./internal/web/dist/site
COPY --from=frontend /src/internal/export/snapshot/dist/build ./internal/export/snapshot/dist/build

# Аргументы для внедрения метаданных сборки
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_TIME

# Сборка статического бинарника с использованием GCC для совместимости с Debian
RUN BUILD_TIME=${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)} \
    && CGO_ENABLED=1 \
           GOOS=linux \
           GOARCH=amd64 \
           go build \
           -ldflags "\
             -linkmode external \
             -extldflags '-static' \
             -s -w \
             -X main.Version=${VERSION} \
             -X main.Commit=${COMMIT} \
       	  -X main.BuildTime=${BUILD_TIME}"\
           -o prism \
           ./cmd/prism


# Stage 2: Runtime
FROM debian:12-slim

# Установка необходимых рантайм-пакетов
RUN apt-get update && apt-get install -y --no-install-recommends \
    chromium \
    chromium-sandbox \
    ca-certificates \
    fonts-liberation \
    && rm -rf /var/lib/apt/lists/*

# Создание непривилегированного пользователя для безопасности
RUN groupadd -r prism && useradd -r -g prism -d /prism prism

WORKDIR /prism

# Конфигурация подключается при запуске.
COPY --from=builder /src/prism .

# Устанавливаем права доступа
RUN chown -R prism:prism /prism

# Запуск от имени пользователя prism
USER prism

EXPOSE 8080

ENTRYPOINT ["./prism"]

