import {
  readError,
  getParameterOptions,
  getViewStatus,
  startLiveDashboard,
  startOutputView,
  type ParameterOptionsResponse,
} from '../../../shared/api';
import { readPrecise } from './precise';

export function requestOptions(id: string, name: string, signal: AbortSignal) {
  return getParameterOptions({ path: { id, name }, signal, cache: 'no-store', parseAs: 'stream' });
}

export function requestView(
  id: string,
  node: string,
  json: string,
  signal: AbortSignal,
  outputRevision?: string,
) {
  const options = {
    path: { id, node_id: node },
    signal,
    cache: 'no-store',
    parseAs: 'stream',
  } as const;
  if (outputRevision === undefined)
    return startLiveDashboard({ ...options, body: {}, bodySerializer: () => json });
  if (!/^[1-9]\d*$/.test(outputRevision)) invalid();
  return startOutputView({
    ...options,
    body: { report_revision: Number(outputRevision) },
    // Ревизия и числовые параметры могут превышать точность Number.
    bodySerializer: () => `{"report_revision":${outputRevision},${json.slice(1)}`,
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

export function viewResult(data: unknown, output: boolean) {
  if (!data || typeof data !== 'object' || !('status' in data)) invalid();
  if (output && data.status === 'unavailable') return { status: 'unavailable' } as const;
  if (
    data.status !== 'ready' ||
    !('generated_at' in data) ||
    typeof data.generated_at !== 'string' ||
    !Number.isFinite(Date.parse(data.generated_at)) ||
    !('cached' in data) ||
    typeof data.cached !== 'boolean' ||
    !('revision' in data) ||
    typeof data.revision !== 'string' ||
    !/^[1-9]\d*$/.test(data.revision)
  )
    invalid();
  const ready = {
    status: data.status,
    generated_at: data.generated_at,
    cached: data.cached,
    revision: data.revision,
  } as const;
  if ('no_data' in data && data.no_data === true && !('result_url' in data))
    return { ...ready, no_data: true };
  if (
    'result_url' in data &&
    typeof data.result_url === 'string' &&
    data.result_url &&
    !('no_data' in data)
  )
    return { ...ready, result_url: data.result_url };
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
      response.status === 200 ? readPrecise(response) : response.json()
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
