import { useLayoutEffect, useState } from 'react';
import { Play } from 'lucide-react';
import { readRuns, runContext, useRun } from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import { useDatasetSource, usePublishedDatasets } from '../../../features/dataset-source';
import { datasetFields, DatasetFields, resolveValues } from '../../../features/report-parameters';
import { pageParams, type ExecuteExplorationData } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Failure } from '../../../shared/ui/Failure';
import { Paging } from '../../../shared/ui/Paging';
import { sensitive } from '../model/library';
import { preserveNumber } from '../model/numbers';
import css from './Exploration.module.css';

export type Props = {
  settings: Record<string, unknown>;
  change: (settings?: Record<string, unknown>) => void;
  busy: boolean;
  unavailable: (kind: 'dataset' | 'run' | 'dashboard', id: string) => void;
  submit: (request: ExecuteExplorationData['body']) => void;
};

export function denied(error: unknown) {
  return (
    error instanceof Error && 'status' in error && [403, 404, 410].includes(Number(error.status))
  );
}

export function execute(disabled: boolean) {
  return (
    <button type="submit" disabled={disabled}>
      <Play size={14} aria-hidden />
      Выполнить
    </button>
  );
}

export function Dataset({ settings, change, busy, submit, unavailable }: Props) {
  const datasets = usePublishedDatasets();
  const id = typeof settings.dataset_id === 'string' ? settings.dataset_id : '';
  const version = typeof settings.version === 'number' ? settings.version : undefined;
  const source = useDatasetSource(id, version);
  const inaccessible = denied(source.error) || denied(datasets.error);
  useLayoutEffect(() => {
    if (id && inaccessible) unavailable('dataset', id);
  }, [id, inaccessible, unavailable]);
  const data = source.error || source.isFetching ? undefined : source.data;
  const table =
    typeof settings.table === 'string' && data?.tables.includes(settings.table)
      ? settings.table
      : '';
  const fields = data ? datasetFields(data) : [];
  const [privateValues, setPrivateValues] = useState<Record<string, string | undefined>>({});
  const saved = settings.values && typeof settings.values === 'object' ? settings.values : {};
  const values = Object.fromEntries(
    fields.map(({ name }) => {
      const value = sensitive.test(name) ? privateValues[name] : Reflect.get(saved, name);
      return [name, typeof value === 'string' ? value : undefined];
    }),
  );
  const { params, errors } = resolveValues(fields, values);
  if (datasets.error) return <Failure error={datasets.error} retry={() => datasets.refetch()} />;
  if (!datasets.data) return <p role="status">Загружаем наборы…</p>;
  if (!datasets.data.length) return <p role="status">Нет опубликованных наборов.</p>;
  return (
    <>
      <form
        className={css.fields}
        onSubmit={(event) => {
          event.preventDefault();
          if (params && data && table && !busy)
            submit({
              kind: 'dataset',
              dataset_id: id,
              version: data.version,
              table,
              dataset_params: JSON.parse(params, preserveNumber),
            });
        }}
      >
        <label>
          Набор данных
          <select
            value={id}
            onChange={(e) => {
              setPrivateValues({});
              change({ dataset_id: e.target.value });
            }}
          >
            <option value="">Выберите набор</option>
            {id && !datasets.data.some((d) => d.id === id) && (
              <option value={id}>Недоступный набор</option>
            )}
            {datasets.data.map((d) => (
              <option key={d.id} value={d.id}>
                {d.label}
              </option>
            ))}
          </select>
        </label>
        {data && (
          <>
            <label>
              Таблица · версия {data.version}
              <select
                value={table}
                onChange={(e) =>
                  change({ ...settings, version: data.version, table: e.target.value })
                }
              >
                <option value="">Выберите таблицу</option>
                {data.tables.map((name) => (
                  <option key={name}>{name}</option>
                ))}
              </select>
            </label>
            <DatasetFields
              fields={fields}
              errors={errors}
              values={values}
              secret={sensitive}
              change={(name, value) => {
                if (sensitive.test(name)) {
                  setPrivateValues({ ...privateValues, [name]: value });
                  change();
                } else change({ ...settings, values: { ...saved, [name]: value } });
              }}
            />
            {execute(busy || !table || !params)}
          </>
        )}
      </form>
      {source.isFetching && <p role="status">Загружаем таблицы…</p>}
      {source.error && <Failure error={source.error} retry={() => source.refetch()} />}
      {data && !data.tables.length && <p role="status">Нет опубликованных таблиц.</p>}
    </>
  );
}

export function Run({ settings, change, busy, submit, unavailable }: Props) {
  const me = useSession();
  const { version } = useSessionState();
  const full = can(me, 'full_journal');
  const [page, setPage] = useState(1);
  const { limit } = pageParams();
  const list = useSourceQuery(['exploration', me.id, 'catalog', 'runs', page], true, (signal) =>
    readRuns({ limit, offset: (page - 1) * limit }, full, signal),
  );
  const id = typeof settings.run_id === 'string' ? settings.run_id : '';
  const runs = list.data?.items.filter((r) => r.mode !== 'dataset' && r.mode !== 'view') ?? [];
  const current = runs.find((r) => r.id === id);
  const other = useRun(id, full, version, 'exploration', !!list.data && !!id && !current);
  const selected = current ?? (other.error ? undefined : other.data?.run);
  const error = !current && (other.error ?? other.data?.unavailable);
  const inaccessible =
    denied(error) ||
    denied(list.error) ||
    (selected &&
      !busy &&
      !list.isFetching &&
      !other.isFetching &&
      !!settings.artifact_id &&
      !selected.result_tables?.some((t) => t.id === settings.artifact_id));
  useLayoutEffect(() => {
    if (id && inaccessible) unavailable('run', id);
  }, [id, inaccessible, unavailable]);
  if (list.error) return <Failure error={list.error} retry={() => list.refetch()} />;
  if (!list.data || list.isFetching) return <p role="status">Загружаем запуски…</p>;
  if (!current && selected) runs.unshift(selected);
  const tables = selected?.result_tables ?? [];
  const table = tables.find((t) => t.id === settings.artifact_id);
  return (
    <>
      {list.data.total > limit && <Paging page={page} total={list.data.total} setPage={setPage} />}
      {!runs.length ? (
        <p role="status">Нет доступных запусков отчётов.</p>
      ) : (
        <form
          className={css.fields}
          onSubmit={(event) => {
            event.preventDefault();
            if (table && !busy)
              submit({ kind: 'run', run_id: id, artifact_id: table.id, table: table.name });
          }}
        >
          <label className={css.run}>
            Запуск отчёта
            <select value={id} onChange={(e) => change({ run_id: e.target.value })}>
              <option value="">Выберите запуск</option>
              {runs.map((run) => (
                <option key={run.id} value={run.id}>
                  {run.report_title || 'Без названия'} · {runContext(run).created} ·{' '}
                  {run.id.slice(0, 8)}
                </option>
              ))}
            </select>
          </label>
          {!!tables.length && (
            <>
              <label>
                Итоговая таблица
                <select
                  value={table?.id ?? ''}
                  onChange={(e) => change({ run_id: id, artifact_id: e.target.value })}
                >
                  <option value="">Выберите таблицу</option>
                  {tables.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} · {t.export_node}
                    </option>
                  ))}
                </select>
              </label>
              {execute(busy || !table)}
            </>
          )}
        </form>
      )}
      {other.isFetching && <p role="status">Загружаем таблицы…</p>}
      {error && <Failure error={error} retry={() => other.refetch()} />}
      {selected && !tables.length && (
        <p role="status">В этом запуске нет доступных итоговых таблиц.</p>
      )}
    </>
  );
}
