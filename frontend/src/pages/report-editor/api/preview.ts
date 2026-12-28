import { readPrecise } from '../../../entities/report';
import { nodeOutcome, readRun, runReason, states } from '../../../entities/run';
import {
  getRunArtifact,
  renderPreviewLayout,
  readError,
  type PreviewArtifact,
} from '../../../shared/api';

function invalid(): never {
  throw new Error('Не удалось прочитать данные предпросмотра.');
}

const types = new Set(['string', 'integer', 'number', 'boolean', 'date', 'datetime', 'duration']);

async function decode(file: Blob) {
  if (file.type.split(';')[0] !== 'application/json') invalid();
  const data = (await readPrecise(await file.text()).catch(invalid)) as PreviewArtifact;
  if (
    !Array.isArray(data?.tables) ||
    (data.sampled !== undefined && data.sampled !== true) ||
    (data.html !== undefined && typeof data.html !== 'string') ||
    (data.script_hashes !== undefined &&
      (!Array.isArray(data.script_hashes) || data.script_hashes.some((h) => typeof h !== 'string')))
  )
    invalid();
  data.tables = data.tables.filter((t) => {
    if (
      typeof t?.name !== 'string' ||
      (t.input_node_id !== undefined && typeof t.input_node_id !== 'string')
    )
      invalid();
    return t.name.toLowerCase() !== '_params';
  });
  for (const t of data.tables) {
    // readPrecise сохраняет числа ячеек как текст. Счётчик нужен как число.
    const count = Number(t.row_count);
    if (
      !Number.isSafeInteger(count) ||
      count < 0 ||
      typeof t.row_count !== 'string' ||
      String(count) !== t.row_count ||
      !Array.isArray(t.columns) ||
      t.columns.some((c) => typeof c?.name !== 'string' || !types.has(c.type)) ||
      !Array.isArray(t.rows) ||
      t.rows.length > count
    )
      invalid();
    t.row_count = count;
    t.rows = t.rows.slice(0, 100);
    if (
      t.rows.some(
        (r) =>
          !Array.isArray(r) ||
          r.length !== t.columns.length ||
          r.some((v) => v !== null && typeof v !== 'string' && typeof v !== 'boolean'),
      )
    )
      invalid();
  }
  const sample = data.sample;
  if (sample !== undefined) {
    const total = data.tables[0]?.row_count;
    if (
      !sample ||
      data.tables.length !== 1 ||
      total === undefined ||
      typeof sample.expires_at !== 'string' ||
      !Number.isFinite(Date.parse(sample.expires_at)) ||
      typeof sample.row_count !== 'string' ||
      String(Math.min(total, 500)) !== sample.row_count ||
      sample.truncated !== total > 500
    )
      invalid();
    sample.row_count = Number(sample.row_count);
  }
  return data;
}

function wait(ms: number, signal: AbortSignal) {
  if (ms > 2147483647) throw new Error('Повторите проверку позже.');
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', cancel);
      resolve();
    }, ms);
    function cancel() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener('abort', cancel, { once: true });
  });
}

function checkExpiry(expires: number) {
  if (Date.now() >= expires)
    throw Object.assign(new Error('Срок хранения результата истёк.'), { status: 410 });
}

export async function readPreview(
  id: string,
  node: string,
  signal: AbortSignal,
  onState: (value: string) => void,
) {
  let delay = 1000;
  let retryAfter = 0;
  for (; ; delay = Math.min(30000, delay * 2)) {
    signal.throwIfAborted();
    if (retryAfter) await wait(retryAfter, signal);
    signal.throwIfAborted();
    const { run, unavailable, retryAfterMs } = await readRun(id, true, signal);
    signal.throwIfAborted();
    if (!run) throw unavailable;
    if (run.mode !== 'preview' || !('type' in run) || run.type !== 'preview') invalid();
    onState(states[run.state]);
    signal.throwIfAborted();
    retryAfter = Math.max(delay, retryAfterMs);
    if (run.state === 'queued' || run.state === 'running') continue;
    if (run.state !== 'succeeded' && run.state !== 'partial') {
      const failed = run.nodes.find((n) => n.state === 'failed');
      const reason = run.error ? runReason(run.error.code) : states[run.state];
      const detail =
        failed && run.error?.code !== 'postgres_syntax_error' ? nodeOutcome(failed) : undefined;
      throw Object.assign(new Error((failed ? failed.node_id + ' · ' : '') + (detail ?? reason)), {
        unavailableSource:
          run.error?.code === 'sample_unavailable' && failed?.code === 'sample_unavailable'
            ? failed.node_id
            : undefined,
        requestId: run.error?.request_id,
        canRetry: false,
      });
    }
    const [file] = run.artifacts;
    if (!file) throw new Error('Результат предпросмотра недоступен.');
    if (
      run.artifacts.length !== 1 ||
      file.format !== 'json' ||
      file.export_node !== node ||
      !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(file.id) ||
      file.download_url !== '/api/v1/runs/' + id + '/artifacts/' + file.id
    )
      invalid();
    const expires = Date.parse(file.expires_at);
    checkExpiry(expires);
    const result = await getRunArtifact({
      path: { id, artifact_id: file.id },
      signal,
      cache: 'no-store',
      redirect: 'error',
    });
    signal.throwIfAborted();
    if (!result.data) {
      const error = readError(result);
      if (error.status !== 409 || String(error.code) !== 'result_not_ready') throw error;
      retryAfter = Math.max(retryAfter, Number(error.retryAfter) * 1000 || 0);
      continue;
    }
    const artifact = await decode(result.data);
    signal.throwIfAborted();
    checkExpiry(expires);
    const checks = run.nodes.filter(
      (n) => n.component === 'qa.assert' && (n.state === 'succeeded' || n.state === 'warned'),
    );
    return { artifact, expires, checks };
  }
}

export async function renderSample(
  id: string,
  node: string,
  layout: string,
  title: string | undefined,
  signal: AbortSignal,
) {
  const target = { node_id: node, title };
  const result = await renderPreviewLayout({
    path: { id },
    body: { ...target, layout: {} },
    signal,
    cache: 'no-store',
    redirect: 'error',
    // Сохраняем точность чисел в исходном JSON макета.
    bodySerializer: () => `{"layout":${layout},${JSON.stringify(target).slice(1)}`,
  });
  signal.throwIfAborted();
  const data = result.data;
  if (!data) throw readError(result);
  if (
    !data.html ||
    typeof data.html !== 'string' ||
    !Array.isArray(data.script_hashes) ||
    data.script_hashes.some((hash) => typeof hash !== 'string') ||
    !Array.isArray(data.blocks) ||
    data.blocks.some(
      (block) =>
        typeof block?.id !== 'string' ||
        !block.id ||
        (block.status !== 'ok' &&
          (block.status !== 'error' ||
            typeof block.error?.path !== 'string' ||
            typeof block.error.code !== 'string' ||
            typeof block.error.message !== 'string')),
    ) ||
    new Set(data.blocks.map((block) => block.id)).size !== data.blocks.length
  )
    invalid();
  const errors = new Map(
    data.blocks.filter((block) => block.status === 'error').map(({ id, error }) => [id, error]),
  );
  return { html: data.html, script_hashes: data.script_hashes, errors };
}
