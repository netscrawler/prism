# Только runtime-стадия: бинарник уже собран локально через `task docker-run`
# (тем же build.Dockerfile, что и раньше) — здесь Go не компилируется, поэтому
# рассогласование версий Go между Dockerfile/build.Dockerfile/go.mod образ не касается.
FROM debian:12-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    chromium \
    chromium-sandbox \
    ca-certificates \
    fonts-liberation \
    && rm -rf /var/lib/apt/lists/*

RUN groupadd -r prism && useradd -r -g prism -d /prism prism

WORKDIR /prism

COPY bin/prism .

RUN chown -R prism:prism /prism

USER prism

EXPOSE 8080

ENTRYPOINT ["./prism"]
