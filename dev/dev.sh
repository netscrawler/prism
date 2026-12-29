#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
state=$root/.prism-dev

# Prism автоматически читает .env из cwd, а Compose предпочитает переменные процесса.
unset "${!PRISM_@}" "${!COMPOSE_@}"
if [[ $(docker context inspect -f '{{.Endpoints.docker.Host}}') != unix://* ]]; then
  echo 'Для dev нужен локальный Docker с Unix-сокетом.' >&2
  exit 1
fi
mkdir -p -m 700 "$state"
if [[ ! -f $state/.env ]]; then
  node - "$state/.env" <<'JS'
const secret = () => require('node:crypto').randomBytes(32).toString('base64');
const settings = [
  'PRISM_DATABASE_PASSWORD=' + secret(),
  'PRISM_SECRETS_KEY=' + secret(),
  'PRISM_BOOTSTRAP_ADMIN_PASSWORD=' + secret(),
  'PRISM_WEB_COOKIE_SECURE=false',
];
require('node:fs').writeFileSync(process.argv[2], settings.join('\n') + '\n', { flag: 'wx', mode: 0o600 });
JS
fi
project=prism-dev-$(printf '%s' "$root" | sha256sum | cut -c1-16)
STUB_HASH=$(sha256sum dev/stub.mjs | cut -d" " -f1)
export STUB_HASH
compose=(docker compose --env-file "$state/.env" -p "$project" -f dev/compose.yaml)
case "$1" in
  down) exec "${compose[@]}" down ;;
  reset) "${compose[@]}" down --volumes ;;
  debug) command -v dlv >/dev/null || { echo 'Установите Delve по инструкции в README.md' >&2; exit 1; } ;;
  up|run) ;;
  *) exit 2 ;;
esac
"${compose[@]}" up -d --wait
psql=("${compose[@]}" exec -T db psql -X -qAt -v ON_ERROR_STOP=1 -U prism -d prism_dev)
examples=$("${psql[@]}" < dev/seed.sql)
echo 'Первый вход: admin, PRISM_BOOTSTRAP_ADMIN_PASSWORD из .prism-dev/.env'
[[ $1 == run || $1 == debug ]] || exit 0

# Не проксируем вход в чужой API, если порт уже занят.
for port in 8080 9090 5173; do
  if (exec 3<>/dev/tcp/127.0.0.1/"$port") 2>/dev/null; then
    echo "Порт $port уже занят" >&2
    exit 1
  fi
done
if [[ ! -x frontend/node_modules/.bin/vite || frontend/package-lock.json -nt frontend/node_modules/.package-lock.json ]]; then
  npm --prefix frontend ci --no-audit --no-fund
fi
npm --prefix frontend run build:snapshot
export CGO_ENABLED=1
backend=("$state/prism")
if [[ $1 == debug ]]; then
  go build -gcflags='all=-N -l' -o "$state/prism-debug" ./cmd/prism
  backend=(dlv --headless --continue --accept-multiclient --listen=127.0.0.1:2345 --api-version=2 exec "$state/prism-debug" --)
else
  go build -o "$state/prism" ./cmd/prism
fi

cd "$state"
"${backend[@]}" run -config "$root/dev/config.yaml" &
api=$!
trap 'kill "$api" ${ui:+"$ui"} 2>/dev/null || true; wait' EXIT
trap 'exit 0' INT TERM
# Delve может продолжать слушать даже после ошибки старта Prism.
for ((attempt=0; attempt<60; attempt++)); do
  if curl --noproxy '*' -fs --max-time 1 http://127.0.0.1:9090/readyz >/dev/null; then
    break
  fi
  kill -0 "$api" 2>/dev/null || exit 1
  sleep 0.5
done
((attempt < 60)) || { echo 'Prism не готов, проверьте журнал запуска' >&2; exit 1; }

cd "$root"
if [[ -n $examples ]]; then
  node dev/demo.mjs "${psql[@]}" <<< "$examples" || echo "Не все примеры готовы. Проверьте журнал и перезапустите task dev." >&2
fi
[[ ! -f $state/demo-password ]] || echo "Демонстрационные файлы: demo, пароль в .prism-dev/demo-password"

cd "$root/frontend"
PRISM_DEV_URL=http://127.0.0.1:8080 ./node_modules/.bin/vite --host 127.0.0.1 --port 5173 --strictPort &
ui=$!
wait -n "$api" "$ui"
