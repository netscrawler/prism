import { readError } from '../../../shared/api';

export async function pages<T>(
  get: (query: {
    limit: number;
    offset: number;
  }) => Promise<{ data?: { items: T[]; total: number }; response?: Response; error?: unknown }>,
) {
  const rows: T[] = [];
  do {
    const result = await get({ limit: 200, offset: rows.length });
    if (!result.data) throw readError({ ...result, error: result.error });
    const { items, total } = result.data;
    rows.push(...items);
    if (rows.length >= total) return rows;
    if (!items.length) throw new Error('Не удалось получить все страницы справочника.');
  } while (true);
}
