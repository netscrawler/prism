import {
  archiveDataset,
  deleteDataset,
  getDataset,
  listDatasetConsumers,
  listDatasets,
  type DatasetConsumer,
  readError,
  type DatasetSummary,
} from '../../../shared/api';

export async function readDatasets(limit: number, offset: number, signal: AbortSignal) {
  const result = await listDatasets({ query: { limit, offset }, signal });
  if (!result.data) throw readError(result);
  const items: DatasetSummary[] = result.data.items;
  return { items, total: result.data.total };
}

export async function readDataset(id: string, signal: AbortSignal) {
  const result = await getDataset({ path: { id }, signal });
  if (!result.data) throw readError(result);
  if (result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить набор данных.');
  return { ...result.data, etag: result.response!.headers.get('ETag') };
}

export async function readConsumers(
  id: string,
  limit: number,
  offset: number,
  signal: AbortSignal,
) {
  const result = await listDatasetConsumers({ path: { id }, query: { limit, offset }, signal });
  if (!result.data) throw readError(result);
  const items: DatasetConsumer[] = result.data.items;
  return { items, total: result.data.total };
}

export async function removeDataset(id: string, etag: string, archive: boolean) {
  const operation = archive ? archiveDataset : deleteDataset;
  const result = await operation({ path: { id }, headers: { 'If-Match': etag } });
  if (!result.response?.ok) throw readError(result);
}
