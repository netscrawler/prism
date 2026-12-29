import {
  createDashboard,
  createLibraryPanel,
  getDashboardDraft,
  publishDashboard,
  readError,
  saveDashboardDraft,
  type DashboardDraft,
  type ExecuteExplorationResponse,
} from '../../../shared/api';
import { appendPanel, convertBoard, convertPanel } from '../model/board';
import { preserveNumber } from '../model/numbers';
import type { TransferRequest } from '../model/transfer';

type Input = {
  target: string;
  steps: TransferRequest[];
  data: ExecuteExplorationResponse;
  name: string;
  saved: unknown;
  index: number;
  id: string;
  signal: AbortSignal;
  onCreated: (id: string) => void;
};

export async function saveBoard({
  target,
  steps,
  data,
  name,
  saved,
  index,
  id,
  signal,
  onCreated,
}: Input): Promise<{ id: string; alert?: string; error?: string }> {
  if (target === 'library' || target === 'append') {
    const panel = convertPanel(steps, data, name, saved, index);
    if (target === 'library') {
      const result = await createLibraryPanel({ body: { name, panel }, signal });
      if (!result.data) throw readError(result);
      return result.data;
    }
    const path = { id };
    const draft = await getDashboardDraft({ path, signal, parseAs: 'stream' });
    if (!draft.response?.ok) throw readError(draft);
    const tag = draft.response.headers.get('ETag');
    if (!tag) throw new Error('Не удалось определить ревизию дашборда.');
    const doc: DashboardDraft = JSON.parse(await draft.response.text(), preserveNumber);
    signal.throwIfAborted();
    const result = await saveDashboardDraft({
      path,
      signal,
      headers: { 'If-Match': tag },
      body: appendPanel(doc, panel),
    });
    if (!result.response?.ok) throw readError(result);
    return { id };
  }

  const publish = target === 'alert';
  const body = convertBoard(steps, data, name, saved, publish ? index : undefined);
  const created = await createDashboard({ body, signal });
  if (!created.data) throw readError(created);
  if (!publish) return created.data;

  const path = created.data;
  onCreated(path.id);
  try {
    signal.throwIfAborted();
    const tag = created.response?.headers.get('ETag');
    if (!tag) throw new Error('Не удалось определить ревизию дашборда.');
    const result = await publishDashboard({ path, signal, headers: { 'If-Match': tag } });
    if (!result.response?.ok) throw readError(result);
    const params = new URLSearchParams({
      dashboard: path.id,
      panel: body.definition.panels[0]!.id,
    });
    return { ...path, alert: '/alert-rules/new?' + params };
  } catch (error) {
    return {
      ...path,
      error:
        'Дашборд создан. Проверьте публикацию. ' + (error instanceof Error ? error.message : ''),
    };
  }
}
