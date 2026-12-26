#!/usr/bin/env bash
# Проверяем сброс в отдельной копии, без доступа к тому основного стенда.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(docker context inspect -f '{{.Endpoints.docker.Host}}') == unix://* ]]
tmp=$(mktemp -d)
unset "${!PRISM_@}"
mkdir "$tmp/migrations"
cp -R migrations/init.sql "$tmp/migrations/"
cp -R dev "$tmp/"
CGO_ENABLED=1 go build -o "$tmp/prism" ./cmd/prism
cd "$tmp"
project=prism-dev-$(printf '%s' "$PWD" | sha256sum | cut -c1-16)
compose=(docker compose --env-file .prism-dev/.env -p "$project" -f dev/compose.yaml)
trap 'if [[ -n ${api:-} ]]; then kill "$api" 2>/dev/null || true; wait; fi; "${compose[@]}" down -v; rm -rf "$tmp"' EXIT
sql() {
  "${compose[@]}" exec -T db psql -U prism -d prism_dev -Atc "$1"
}
check_active() {
  [[ $(sql "select count(*) from reports where active and (dsl->'active')::text = 'true'") == 8 ]]
}
check_no_runs() {
  local pending
  pending=$("${psql[@]}" < dev/seed.sql)
  [[ -z $pending ]]
}

echo PRISM_DATABASE_HOST=invalid.invalid > .env
export COMPOSE_PROJECT_NAME=unrelated
PRISM_DATABASE_PASSWORD=ignored bash dev/dev.sh up
[[ $("${compose[@]}" port db 5432) == 127.0.0.1:15432 ]]
[[ $("${compose[@]}" port stub 8081) == 127.0.0.1:18081 ]]
curl --noproxy '*' -fsSI http://127.0.0.1:18081/ >/dev/null
check_active
sql "delete from recipients where name = 'Склад · Демо'"
sql "update reports set dsl = jsonb_set(dsl::jsonb, '{title}', to_jsonb('Мой отчёт'::text)) where name = 'Sales';
     delete from reports where name not in ('Sales', 'Tickets');
     delete from report_names where name_norm not in ('sales', 'tickets')"
bash dev/dev.sh down
bash dev/dev.sh up
[[ $(sql "select dsl->>'title' from reports where name = 'Sales'") == 'Мой отчёт' ]]
[[ $(sql 'select count(*) from report_versions') == 8 ]]
psql=("${compose[@]}" exec -T db psql -X -qAt -v ON_ERROR_STOP=1 -U prism -d prism_dev)
examples=$("${psql[@]}" < dev/seed.sql)
[[ $(sql "select count(*) from recipients") == 2 ]]
[[ $(wc -l <<< "$examples") == 7 && $examples != *000000000001* ]]
sql "update alert_rules set enabled = true"
examples=$("${psql[@]}" < dev/seed.sql)
[[ $(wc -l <<< "$examples") == 4 && $examples != *manual* ]]
bash dev/dev.sh reset
[[ $(sql 'select count(*) from reports where active') == 8 ]]
[[ $(cat .env) == PRISM_DATABASE_HOST=invalid.invalid ]]

(cd .prism-dev && exec ../prism run -config ../dev/config.yaml) > api.log 2>&1 &
api=$!
for ((attempt=0; attempt<60; attempt++)); do
  if curl --noproxy '*' -fs --max-time 1 http://127.0.0.1:9090/readyz >/dev/null; then break; fi
  sleep 0.5
done
kill -0 "$api" && ((attempt < 60)) || { tail api.log; exit 1; }
"${psql[@]}" < dev/seed.sql | node dev/demo.mjs "${psql[@]}"
# Воспроизводим старый стенд после восьми успешных запусков.
sql "update reports set dsl = replace(dsl::text, '\"active\": true, ', '')::json;
     update report_versions set dsl = replace(dsl::text, '\"active\": true, ', '')::json"
history=$(sql 'select dsl::text from report_versions order by report_id')
[[ $(sql "select count(*) from reports where dsl->'active' is null") == 8 ]]
check_no_runs
check_active
[[ $(sql 'select dsl::text from report_versions order by report_id') == "$history" ]]
check_no_runs
sql "update reports r set dsl = (' ' || v.dsl::text)::json from report_versions v
     where v.report_id = r.id and r.name = 'Budget';
     update reports r set dsl = v.dsl, revision = 2 from report_versions v
     where v.report_id = r.id and r.name = 'Shift';
     update reports r set dsl = v.dsl from report_versions v
     where v.report_id = r.id and r.name = 'Funnel';
     insert into report_crons (report_id, cron_id)
     select r.id, c.id from reports r cross join crons c where r.name = 'Funnel' limit 1"
check_no_runs
[[ $(sql "select count(*) from reports where dsl->'active' is null") == 3 ]]
[[ $(sql "select count(*) from runs where state = 'succeeded'") == 8 ]]
[[ $(sql 'select count(*) from dashboard_versions where size_bytes > 0') -ge 2 ]]
[[ $(sql "select string_agg(distinct format, ',' order by format) from artifacts where size_bytes > 0") == csv,html,pdf,png,text,xlsx ]]
[[ $(sql 'select count(*) from crons where is_active') == 0 ]]
[[ $(sql 'select count(*) from delivery_intents') == 0 ]]
[[ $(sql 'select count(*) from alert_rules where not enabled') == 1 ]]
[[ $(sql 'select count(*) from recipients') == 2 ]]
echo 'Dev lifecycle OK'
