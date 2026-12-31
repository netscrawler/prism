import { useEffect, useLayoutEffect, useMemo, useReducer } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import type { Tab } from './pipeline';
import type { TransferRequest } from './transfer';
import { isApplication } from './tabs';
import { sensitive } from './library';
import { readPrecise } from '../../../entities/report';
import {
  createExplorationSession,
  endExplorationSession,
  executeExploration,
  executeExplorationSql,
  getDatasetSource,
  importExplorationFile,
  type ImportExplorationFileData,
  viewDashboard,
  type ExecuteExplorationSqlData,
  readError,
  resumeExplorationSession,
  type ExecuteExplorationData,
  type ExecuteExplorationResponse,
} from '../../../shared/api';

export type FileRequest = { kind: 'file'; file: Blob } & ImportExplorationFileData['query'];

type SqlStep = ExecuteExplorationSqlData['body'] & { previous?: boolean };

function sqlRequest({ previous, ...body }: SqlStep, name?: string) {
  if (previous) {
    if (body.kind !== 'duckdb' || !name) throw new Error('Недоступна таблица предыдущего шага.');
    body.sql = `WITH input AS (SELECT * FROM "${name.replaceAll('"', '""')}")\nSELECT * FROM (\n${body.sql}\n) AS output`;
  }
  return body;
}

function transferSteps(
  step: TransferRequest,
  columns: ExecuteExplorationResponse['columns'],
  previous?: TransferRequest[],
) {
  if (step.kind === 'file' || step.kind === 'dashboard' || step.kind === 'run') return;
  const params =
    step.kind === 'dataset' ? step.dataset_params : 'params' in step ? step.params : undefined;
  if (Object.keys(params ?? {}).some((key) => sensitive.test(key))) return;
  // Коллектор PostgreSQL не добавляет суффиксы дублям, а замена $параметров меняет имена выражений DuckDB.
  if (
    'sql' in step &&
    columns?.length &&
    (step.kind === 'duckdb'
      ? Object.keys(params ?? {}).length
      : columns.some((c) => /_\d+$/.test(c.name)))
  )
    step = { ...step, aliases: columns.map((c) => c.name) };
  if ('previous' in step && step.previous) return previous && [...previous, step];
  return [step];
}

export type ExecutionResult = {
  editor?: Tab;
  received?: Date;
  selection?: boolean;
  preview?: number;
  privateInputs?: boolean;
  steps?: TransferRequest[];
  loading?: boolean;
  started?: number;
  error?: string;
  data?: ExecuteExplorationResponse;
  raw?: string;
  duration?: number;
};

function elapsed(started?: number) {
  return started === undefined ? undefined : Math.round(performance.now() - started);
}

const expired = 'Сессия истекла. Запустите чтение ещё раз.';

export function createExecution(
  account: string,
  notify: () => void,
  reset?: (scope: 'catalog' | 'history' | 'datasets') => void,
) {
  let exploration: string | undefined;
  const key = 'prism.exploration.' + account;
  const requests = new Map<string, AbortController>();
  // Секреты живут только в полях редактора. После их сброса сравнить значения нельзя.
  const privateInputs = new Set<string>();
  const selected = new Map<string, number>();
  const loaded = new Set<string>();
  // После возобновления браузер не знает источники ранее загруженных таблиц.
  const unknownSources = '*';
  const dependencies = new Map<string, Set<string>>();
  let id: string | undefined;
  let operation: AbortController | undefined;
  let message: string | undefined;
  let results = new Map<string, ExecutionResult[]>();
  let tables: Pick<ExecuteExplorationResponse, 'name' | 'columns'>[] = [];

  function clear(tab: string) {
    requests.get(tab)?.abort();
    requests.delete(tab);
    privateInputs.delete(tab);
    selected.delete(tab);
    dependencies.delete(tab);
    if (!results.has(tab)) return;
    results = new Map(results);
    results.delete(tab);
    notify();
  }

  function revoke(denied: Set<string>, except?: string) {
    tables = [];
    for (const [other, sources] of dependencies) {
      if (
        other !== except &&
        (sources.has(unknownSources) || Array.from(sources).some((source) => denied.has(source)))
      )
        clear(other);
    }
  }

  let channel: BroadcastChannel | undefined;

  function clearResults() {
    for (const request of requests.values()) request.abort();
    requests.clear();
    privateInputs.clear();
    selected.clear();
    dependencies.clear();
    results = new Map();
    tables = [];
  }

  function exportDenied() {
    clearResults();
    message = 'Не удалось подтвердить доступ при последней попытке выгрузки.';
    notify();
  }

  function unavailable(kind: 'dataset' | 'run' | 'dashboard', id: string) {
    const source = kind + ':' + id.toLowerCase();
    revoke(new Set([source]));
    reset?.('history');
    if (kind === 'dataset') channel?.postMessage(source);
  }

  function forget(reason: string) {
    clearResults();
    loaded.clear();
    message = reason;
    try {
      if (localStorage.getItem(key) === id) localStorage.removeItem(key);
    } catch {
      message += ' Не удалось удалить идентификатор из браузера.';
    }
    id = undefined;
    notify();
  }

  async function session(action: 'create' | 'resume' | 'end') {
    const request = new AbortController();
    operation = request;
    message = undefined;
    notify();
    const options = { path: { session_id: id! }, signal: request.signal };
    try {
      if (action === 'end') {
        const result = await endExplorationSession(options);
        if (request.signal.aborted) return;
        if (result.response?.status === 204) forget('Сессия завершена. Временные данные удалены.');
        else if (result.response?.status === 404) forget(expired);
        else throw readError(result);
        return;
      }
      const result =
        action === 'resume'
          ? await resumeExplorationSession(options)
          : await createExplorationSession({ signal: request.signal });
      if (request.signal.aborted) return;
      if (result.response?.status === 404 && action === 'resume') return forget(expired);
      if (!result.data) throw readError(result);
      id = result.data.id;
      if (action === 'create') {
        try {
          localStorage.setItem(key, id);
        } catch {
          message = 'Браузер не сохранит сессию после закрытия страницы.';
        }
      }
    } catch (error) {
      if (!request.signal.aborted)
        message =
          action === 'end'
            ? 'Не удалось завершить сессию. Повторите попытку.'
            : 'Не удалось открыть сессию. ' +
              (error instanceof Error ? error.message : 'Повторите попытку.');
    } finally {
      if (operation === request) {
        operation = undefined;
        notify();
      }
    }
  }

  function start() {
    if (typeof window !== 'undefined' && typeof BroadcastChannel !== 'undefined') {
      channel = new BroadcastChannel('prism.exploration.access.' + account);
      channel.onmessage = ({ data }) => {
        if (typeof data !== 'string') return;
        if (data.startsWith('dataset:')) revoke(new Set([data]));
        else if (data === id) exportDenied();
        reset?.('history');
        reset?.('datasets');
      };
    }
    try {
      const saved = localStorage.getItem(key);
      if (saved && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(saved)) {
        id = saved;
        loaded.add(unknownSources);
        void session('resume');
      }
    } catch {
      message = 'Браузер не разрешил восстановить сессию.';
      notify();
    }
    return () => {
      channel?.close();
      channel = undefined;
      operation?.abort();
      operation = undefined;
      for (const request of requests.values()) request.abort();
      requests.clear();
    };
  }

  function cancel(tab: string) {
    const current = results.get(tab);
    const active = current?.at(-1);
    if (!current || !active?.loading) return;
    requests.get(tab)?.abort();
    requests.delete(tab);
    results = new Map(results).set(tab, [
      ...current.slice(0, -1),
      { error: 'Выполнение отменено.', duration: elapsed(active.started) },
    ]);
    notify();
  }

  async function run(
    target: string | Tab,
    input: FileRequest | ExecuteExplorationData['body'] | SqlStep[],
    {
      repeat,
      selection,
      preview,
    }: { repeat?: boolean; selection?: boolean; preview?: number } = {},
  ) {
    if (!account || operation) return;
    const tab = typeof target === 'string' ? target : target.id;
    clear(tab);
    const request = new AbortController();
    requests.set(tab, request);
    const secretIndex = Array.isArray(input)
      ? input.findIndex((step) =>
          Object.keys(step.params ?? {}).some((name) => sensitive.test(name)),
        )
      : -1;
    if (secretIndex >= 0) privateInputs.add(tab);
    const { signal } = request;
    const done: ExecutionResult[] = [];
    let started: number | undefined;
    message = undefined;
    function publish(last?: ExecutionResult) {
      results = new Map(results).set(tab, last ? [...done, last] : done);
      notify();
    }
    try {
      for (const step of Array.isArray(input) ? input : [input]) {
        const requestStep = exploration ? { ...step, exploration_id: exploration } : step;
        const body =
          'sql' in requestStep ? sqlRequest(requestStep, done.at(-1)?.data?.name) : requestStep;
        let sourceId: string | undefined;
        if (body.kind === 'dataset') sourceId = 'dataset:' + body.dataset_id.toLowerCase();
        else if (body.kind === 'run') sourceId = 'run:' + body.run_id.toLowerCase();
        else if (body.kind === 'dashboard')
          sourceId = 'dashboard:' + body.dashboard_id.toLowerCase();
        else if (body.kind === 'postgres' && 'sql' in body)
          sourceId = 'postgres:' + body.connection?.trim();
        else if (body.kind !== 'file' && isApplication(body.kind))
          sourceId = body.kind + ':' + body.connection;
        // Запрос DuckDB наследует источники, уже загруженные в эту сессию.
        if (sourceId) dependencies.set(tab, new Set([sourceId]));
        if (body.kind === 'duckdb') dependencies.set(tab, new Set(loaded));

        function checkAccess(status?: number) {
          if (signal.aborted || !status || ![403, 404, 410].includes(status)) return;
          reset?.('catalog');
          done.length = 0;
          const sources = dependencies.get(tab) ?? new Set<string>();
          revoke(sources, tab);
          for (const source of sources) {
            if (source.startsWith('dataset:')) {
              reset?.('datasets');
              channel?.postMessage(source);
            }
          }
          dependencies.delete(tab);
        }

        started = 'sql' in body ? performance.now() : undefined;
        publish({ loading: true, started });
        if (repeat && body.kind === 'dataset') {
          const source = await getDatasetSource({
            path: { id: body.dataset_id },
            query: { version: body.version },
            signal,
          });
          if (signal.aborted) return;
          if (!source.data) {
            checkAccess(source.response?.status);
            throw readError(source);
          }
          if (source.data.parameters.some((p) => sensitive.test(p.name))) {
            return publish({ error: 'Введите чувствительные параметры повторно.' });
          }
        }
        if (repeat && body.kind === 'dashboard') {
          const source = await viewDashboard({
            path: { id: body.dashboard_id },
            body: { panels: [] },
            signal,
          });
          if (signal.aborted) return;
          if (!source.data) {
            checkAccess(source.response?.status);
            throw readError(source);
          }
          if (source.data.filters?.some(({ id }) => sensitive.test(id))) {
            return publish({ error: 'Введите чувствительные фильтры повторно.' });
          }
        }
        if (!id) await session('create');
        if (signal.aborted) return;
        if (!id) return clear(tab);
        const path = { session_id: id };
        const options = { path, signal, parseAs: 'stream' as const };
        const result =
          body.kind === 'file'
            ? await importExplorationFile({
                ...options,
                body: body.file,
                query: { format: body.format, exploration_id: body.exploration_id },
              })
            : 'sql' in body
              ? await executeExplorationSql({ ...options, body })
              : await executeExploration({ ...options, body });
        if (!result.response?.ok) {
          if (body.kind === 'file') {
            if (result.response?.status === 413)
              throw new Error('Таблица превышает допустимый размер файла.');
            if (result.response?.status === 400)
              throw new Error(
                'Не удалось прочитать таблицу. Проверьте формат и заголовки столбцов.',
              );
          }
          checkAccess(result.response?.status);
          // Сервер возвращает 404 и при отзыве доступа к подключению.
          if (result.response?.status === 404 && !signal.aborted) {
            const check = await resumeExplorationSession({ path, signal });
            if (!signal.aborted && check.response?.status === 404) return forget(expired);
            if (exploration && check.data)
              throw new Error(
                'Исследование или источник недоступны. Проверьте право выполнения и собственные права на источник.',
              );
          }
          throw readError(result);
        }
        const raw = await result.response.text();
        const data = (await readPrecise(raw)) as ExecuteExplorationResponse & {
          duration_ms?: number;
        };
        if (signal.aborted) return;
        if (sourceId) loaded.add(sourceId);
        done.push({
          editor: typeof target === 'string' ? undefined : target,
          received: new Date(),
          selection,
          preview,
          privateInputs: secretIndex >= 0 && done.length >= secretIndex,
          raw,
          data,
          duration: data.duration_ms,
          steps: transferSteps(step, data.columns, done.at(-1)?.steps),
        });
        if (data.name) tables = [...tables, { name: data.name, columns: data.columns }];
      }
      publish();
    } catch (error) {
      if (!signal.aborted)
        publish({
          duration: elapsed(started),
          error: error instanceof Error ? error.message : 'Не удалось выполнить запрос.',
        });
    } finally {
      if (!signal.aborted) requests.delete(tab);
      reset?.('history');
    }
  }

  async function checkExport(signal: AbortSignal) {
    if (!id || operation) return false;
    const result = await resumeExplorationSession({
      path: { session_id: id },
      query: { export: true, exploration_id: exploration },
      signal,
    });
    if (signal.aborted || operation) return false;
    if ([403, 404, 410].includes(result.response?.status ?? 0)) {
      exportDenied();
      reset?.('history');
      reset?.('datasets');
      channel?.postMessage(id);
      return false;
    }
    return result.data?.id === id;
  }

  function end() {
    if (id && !operation) return session('end');
  }

  return {
    start,
    setExploration(value?: string) {
      exploration = value;
    },
    checkExport,
    unavailable,
    run,
    clear,
    cancel,
    end,
    forgetInputs(tab: string) {
      if (privateInputs.delete(tab)) notify();
    },
    select(tab: string, index: number) {
      selected.set(tab, index);
      notify();
    },
    getState: () => ({
      privateInputs,
      selected,
      active: !!id,
      busy: !!operation,
      message,
      results,
      tables,
    }),
  };
}

export function useExecution(account: string, exploration?: string) {
  const [, notify] = useReducer((v: number) => v + 1, 0);
  const client = useQueryClient();
  const model = useMemo(
    () =>
      createExecution(account, notify, (scope) => {
        if (scope === 'datasets') {
          void client.resetQueries({ queryKey: ['published-datasets'] });
          void client.resetQueries({ queryKey: ['dataset-source'] });
        } else void client.resetQueries({ queryKey: ['exploration', account, scope] });
      }),
    [account, client],
  );
  useLayoutEffect(() => model.setExploration(exploration), [model, exploration]);
  useEffect(() => (account ? model.start() : undefined), [model, account]);
  const { forgetInputs, select, run, clear, cancel, end, unavailable, checkExport } = model;
  return {
    ...model.getState(),
    forgetInputs,
    select,
    run,
    clear,
    cancel,
    end,
    unavailable,
    checkExport,
  };
}
