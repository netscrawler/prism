import { getDataset, listDatasets, readError, type DatasetSummary } from '../../../shared/api';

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
  return result.data;
}
