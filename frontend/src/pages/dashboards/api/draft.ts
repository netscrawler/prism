import { serializeLayout } from '../model/serialize';
import {
  getDashboard,
  getDashboardDraft,
  readError,
  saveDashboardDraft,
  type DashboardDraft,
} from '../../../shared/api';

function revision(response: Response) {
  const tag = response.headers.get('ETag');
  if (!tag) throw new Error('Не удалось определить ревизию дашборда.');
  return tag;
}

export async function loadDraft(id: string, signal: AbortSignal) {
  const path = { id };
  const card = await getDashboard({ path, signal });
  if (!card.data) throw readError(card);
  const { level } = card.data;
  if (level === 'view' || level === 'export')
    throw Object.assign(new Error('Нет доступа к редактору.'), { status: 403 });
  const result = await getDashboardDraft({ path, signal, parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  const raw = await result.response.text();
  const doc: DashboardDraft = JSON.parse(raw);
  return { doc, raw, level, etag: revision(result.response) };
}

export async function saveDraft(
  id: string,
  base: Awaited<ReturnType<typeof loadDraft>>,
  doc: DashboardDraft,
) {
  const raw = serializeLayout(doc, base.raw);
  const result = await saveDashboardDraft({
    path: { id },
    headers: { 'If-Match': base.etag },
    body: doc,
    bodySerializer: () => raw,
  });
  if (!result.response?.ok) throw readError(result);
  return { ...base, doc, raw, etag: revision(result.response) };
}
