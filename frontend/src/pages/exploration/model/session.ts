import { useEffect, useMemo, useReducer } from 'react';
import { readPrecise } from '../../../entities/report';
import {
  createExplorationSession,
  endExplorationSession,
  executeExploration,
  readError,
  resumeExplorationSession,
  type ExecuteExplorationData,
  type ExecuteExplorationResponse,
} from '../../../shared/api';

export type ExecutionResult = {
  loading?: boolean;
  error?: string;
  data?: ExecuteExplorationResponse;
  raw?: string;
};

const expired = 'Сессия истекла. Запустите чтение ещё раз.';

export function createExecution(account: string, notify: () => void) {
  const key = 'prism.exploration.' + account;
  const requests = new Map<string, AbortController>();
  let id: string | undefined;
  let operation: AbortController | undefined;
  let message: string | undefined;
  let results = new Map<string, ExecutionResult>();

  function clear(tab: string) {
    requests.get(tab)?.abort();
    requests.delete(tab);
    if (!results.has(tab)) return;
    results = new Map(results);
    results.delete(tab);
    notify();
  }

  function forget(reason: string) {
    for (const request of requests.values()) request.abort();
    requests.clear();
    results = new Map();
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
    try {
      const saved = localStorage.getItem(key);
      if (saved && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(saved)) {
        id = saved;
        void session('resume');
      }
    } catch {
      message = 'Браузер не разрешил восстановить сессию.';
      notify();
    }
    return () => {
      operation?.abort();
      operation = undefined;
      for (const request of requests.values()) request.abort();
      requests.clear();
    };
  }

  async function run(tab: string, body: ExecuteExplorationData['body']) {
    if (!account || operation) return;
    clear(tab);
    const request = new AbortController();
    requests.set(tab, request);
    const { signal } = request;
    results = new Map(results).set(tab, { loading: true });
    message = undefined;
    notify();
    try {
      if (!id) await session('create');
      if (signal.aborted) return;
      if (!id) return clear(tab);
      const path = { session_id: id };
      const result = await executeExploration({ path, body, signal, parseAs: 'stream' });
      if (!result.response?.ok) {
        // Сервер возвращает 404 и при отзыве доступа к подключению.
        if (result.response?.status === 404 && !signal.aborted) {
          const check = await resumeExplorationSession({ path, signal });
          if (!signal.aborted && check.response?.status === 404) return forget(expired);
        }
        throw readError(result);
      }
      const raw = await result.response.text();
      const data = (await readPrecise(raw)) as ExecuteExplorationResponse;
      if (!signal.aborted) results = new Map(results).set(tab, { data, raw });
    } catch (error) {
      if (!signal.aborted)
        results = new Map(results).set(tab, {
          error: error instanceof Error ? error.message : 'Не удалось прочитать таблицу.',
        });
    } finally {
      if (!signal.aborted) {
        requests.delete(tab);
        notify();
      }
    }
  }

  function end() {
    if (id && !operation) return session('end');
  }

  return {
    start,
    run,
    clear,
    end,
    getState: () => ({ active: !!id, busy: !!operation, message, results }),
  };
}

export function useExecution(account: string) {
  const [, notify] = useReducer((v: number) => v + 1, 0);
  const model = useMemo(() => createExecution(account, notify), [account]);
  useEffect(() => (account ? model.start() : undefined), [model, account]);
  const { run, clear, end } = model;
  return { ...model.getState(), run, clear, end };
}
