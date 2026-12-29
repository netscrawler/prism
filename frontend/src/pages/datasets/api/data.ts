import { readPrecise } from '../../../entities/report';
import {
  listDatasetResults,
  queryDataset,
  readError,
  restoreDatasetResult,
  type DatasetResult,
  type DatasetResultVersion,
} from '../../../shared/api';

export type Selection = { id: string; version: number; table: string; params: string };

function request({ id, version, table, params }: Selection) {
  const body = { table, version };
  return {
    path: { id },
    body,
    bodySerializer: () => JSON.stringify(body).slice(0, -1) + ',"params":' + params + '}',
  };
}

export async function readRows(selection: Selection) {
  const { table, version } = selection;
  const result = await queryDataset({ ...request(selection), parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  // readPrecise сохраняет числа, включая версию, в виде исходных строк.
  const data = (await readPrecise(result.response)) as Omit<DatasetResult, 'version'> & {
    version: string;
  };
  if (data.table !== table || data.version !== String(version))
    throw new Error('Получена другая таблица или версия набора.');
  return data;
}

export type SavedResult = Omit<DatasetResultVersion, 'id'> & { id: string };

export async function readResults(selection: Selection) {
  const result = await listDatasetResults({ ...request(selection), parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  const { items } = (await readPrecise(result.response)) as { items: SavedResult[] };
  if (items.some(({ id }) => !/^[1-9]\d{0,18}$/.test(id) || BigInt(id) > 9223372036854775807n))
    throw new Error('Не удалось проверить номер версии данных.');
  return items;
}

export async function restoreResult({
  selection,
  resultId,
}: {
  selection: Selection;
  resultId: string;
}) {
  // SDK объявляет int64 числом, сериализатор пути принимает исходные цифры без округления.
  const result = await restoreDatasetResult({
    ...request(selection),
    path: { id: selection.id, result_id: resultId as unknown as number },
  });
  if (!result.response?.ok) throw readError(result);
}
