import { readPrecise } from '../../../entities/report';
import { queryDataset, readError, type DatasetResult } from '../../../shared/api';

export async function readRows(id: string, version: number, table: string, params: string) {
  const body = { table, version };
  const result = await queryDataset({
    path: { id },
    body,
    bodySerializer: () => JSON.stringify(body).slice(0, -1) + ',"params":' + params + '}',
    parseAs: 'stream',
  });
  if (!result.response?.ok) throw readError(result);
  // readPrecise сохраняет числа, включая версию, в виде исходных строк.
  const data = (await readPrecise(result.response)) as Omit<DatasetResult, 'version'> & {
    version: string;
  };
  if (data.table !== table || data.version !== String(version))
    throw new Error('Получена другая таблица или версия набора.');
  return data;
}
