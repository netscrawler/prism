import {
  readError,
  getParameterOptions,
  getViewStatus,
  startLiveDashboard,
  type DashboardLiveResponse,
  type ParameterOptionsResponse,
} from '../../../shared/api';
import { readPrecise } from './precise';

export function requestOptions(id: string, name: string, signal: AbortSignal) {
  return getParameterOptions({ path: { id, name }, signal, cache: 'no-store', parseAs: 'stream' });
}

export function requestLive(id: string, node: string, json: string, signal: AbortSignal) {
  return startLiveDashboard({
    path: { id, node_id: node },
    body: {},
    bodySerializer: () => json,
    signal,
    cache: 'no-store',
    parseAs: 'stream',
  });
}

function pause(signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', cancel);
      resolve();
    }, 1000);
    function cancel() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener('abort', cancel, { once: true });
  });
}

function invalid(): never {
  throw new Error('Не удалось прочитать результат расчёта. Обновите данные.');
}

export function optionValues(data: unknown): ParameterOptionsResponse['values'] {
  if (
    !data ||
    typeof data !== 'object' ||
    !('values' in data) ||
    !Array.isArray(data.values) ||
    !data.values.every((v) => typeof v === 'string' || typeof v === 'boolean')
  )
    invalid();
  return data.values.slice(0, 1000);
}

export function liveResult(data: unknown): DashboardLiveResponse {
  if (!data || typeof data !== 'object' || !('status' in data) || data.status !== 'ready')
    invalid();
  if ('no_data' in data && data.no_data === true && !('result_url' in data))
    return { status: 'ready', no_data: true };
  if (
    'result_url' in data &&
    typeof data.result_url === 'string' &&
    data.result_url &&
    !('no_data' in data)
  )
    return { status: 'ready', result_url: data.result_url };
  invalid();
}

export type ViewReply = { response?: Response; error?: unknown };

export type OnWait = (wait: string, url?: string) => void;

export async function awaitView(
  id: string,
  signal: AbortSignal,
  reply: ViewReply & { wait?: string },
  onWait?: OnWait,
) {
  let { wait } = reply;
  if (wait !== undefined && !/^[!-~]+$/.test(wait)) invalid();
  let retried = false;
  for (;;) {
    signal.throwIfAborted();
    if (wait) {
      await pause(signal);
      signal.throwIfAborted();
      reply = await getViewStatus({
        path: { id },
        headers: { 'X-View-Wait': wait },
        signal,
        cache: 'no-store',
        parseAs: 'stream',
      });
      signal.throwIfAborted();
      if (!reply.response && !retried) {
        retried = true;
        continue;
      }
    }
    const { response, error } = reply;
    if (!response?.ok) throw readError({ response, error });
    const body: unknown = await (
      response.status === 200 && !onWait ? readPrecise(response) : response.json()
    ).catch(invalid);
    signal.throwIfAborted();
    if (response.status === 200) return body;
    if (
      response.status !== 202 ||
      !body ||
      typeof body !== 'object' ||
      !('status' in body) ||
      body.status !== 'refreshing' ||
      !('wait_id' in body) ||
      typeof body.wait_id !== 'string' ||
      !/^[!-~]+$/.test(body.wait_id) ||
      (wait && body.wait_id !== wait)
    )
      invalid();
    if (!wait && onWait) {
      const url = 'result_url' in body ? body.result_url : undefined;
      if (
        url !== undefined &&
        (typeof url !== 'string' || !url || ('no_data' in body && body.no_data === true))
      )
        invalid();
      onWait(body.wait_id, url);
    }
    wait = body.wait_id;
    retried = false;
  }
}
