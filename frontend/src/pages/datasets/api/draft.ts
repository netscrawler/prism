import { findNodeAtLocation as at } from 'jsonc-parser';
import { parseSource } from '../../../entities/report-draft';
import {
  getDatasetDraft,
  createDataset,
  saveDatasetDraft,
  publishDataset,
  refreshDataset,
  readError,
  type DatasetDraft,
} from '../../../shared/api';

export const empty = {
  name: '',
  description: '',
  text: '{"schema_version":2,"nodes":[],"outputs":[]}',
};
export type Document = typeof empty;

function revision(response: Response) {
  const etag = response.headers.get('ETag');
  if (!etag) throw new Error('Не удалось определить ревизию. Откройте набор заново.');
  return etag;
}

export async function loadDraft(id: string, signal: AbortSignal) {
  const result = await getDatasetDraft({ path: { id }, signal, parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  const raw = await result.response.text();
  const root = parseSource(raw);
  const graph = at(root, ['definition']);
  const name = at(root, ['name'])?.value;
  if (graph?.type !== 'object' || typeof name !== 'string')
    throw new Error('Не удалось прочитать черновик.');
  const text = raw.slice(graph.offset, graph.offset + graph.length);
  const description: string = at(root, ['description'])?.value ?? '';
  return { doc: { name, description, text }, etag: revision(result.response) };
}

export async function save(doc: Document, id?: string, etag?: string) {
  const { text, ...fields } = doc;
  // Числа и настройки вне изменённых полей сохраняем в исходной записи.
  const body: DatasetDraft = { ...fields, definition: JSON.parse(text) };
  const bodySerializer = () => JSON.stringify(fields).slice(0, -1) + ',"definition":' + text + '}';
  if (!id) {
    const result = await createDataset({ body, bodySerializer });
    if (!result.data) throw readError(result);
    return { id: result.data.id };
  }
  if (!etag) throw new Error('Откройте набор заново.');
  const result = await saveDatasetDraft({
    path: { id },
    headers: { 'If-Match': etag },
    body,
    bodySerializer,
  });
  if (!result.response?.ok) throw readError(result);
  return { etag: revision(result.response) };
}

export async function publish(id: string, etag: string) {
  const result = await publishDataset({ path: { id }, headers: { 'If-Match': etag } });
  if (!result.data) throw readError(result);
  return { version: result.data.version, etag: revision(result.response!) };
}

export async function refresh(id: string) {
  const result = await refreshDataset({ path: { id } });
  if (!result.response?.ok) throw readError(result);
}
