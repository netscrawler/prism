import {
  listDatasetVersions,
  pages,
  readError,
  rollbackDataset,
  type DatasetVersionMetadata,
} from '../../../shared/api';

export function readVersions(id: string, signal: AbortSignal) {
  return pages<DatasetVersionMetadata>((query) =>
    listDatasetVersions({ path: { id }, query, signal }),
  );
}

export async function rollback(id: string, version: number, etag: string) {
  const result = await rollbackDataset({
    path: { id },
    body: { version },
    headers: { 'If-Match': etag },
  });
  if (!result.data) throw readError(result);
}
