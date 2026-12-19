#!/usr/bin/env bash
# Проверяем сброс в отдельной копии, без доступа к тому основного стенда.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(docker context inspect -f '{{.Endpoints.docker.Host}}') == unix://* ]]
tmp=$(mktemp -d)
mkdir "$tmp/migrations"
cp -R migrations/init.sql "$tmp/migrations/"
cp -R dev "$tmp/"
cd "$tmp"
project=prism-dev-$(printf '%s' "$PWD" | sha256sum | cut -c1-16)
compose=(docker compose --env-file .prism-dev/.env -p "$project" -f dev/compose.yaml)
trap '"${compose[@]}" down -v; rm -rf "$tmp"' EXIT
sql() {
  "${compose[@]}" exec -T db psql -U prism -d prism_dev -Atc "$1"
}

echo PRISM_DATABASE_HOST=invalid.invalid > .env
export COMPOSE_PROJECT_NAME=unrelated
PRISM_DATABASE_PASSWORD=ignored bash dev/dev.sh up
[[ $("${compose[@]}" port db 5432) == 127.0.0.1:15432 ]]
[[ $("${compose[@]}" port stub 8081) == 127.0.0.1:18081 ]]
[[ $(sql 'select count(*) from reports') == 2 ]]
sql 'update reports set active = false'
bash dev/dev.sh down
bash dev/dev.sh up
[[ $(sql 'select count(*) from reports where not active') == 2 ]]
bash dev/dev.sh reset
[[ $(sql 'select count(*) from reports where active') == 2 ]]
[[ $(cat .env) == PRISM_DATABASE_HOST=invalid.invalid ]]
echo 'Dev lifecycle OK'
