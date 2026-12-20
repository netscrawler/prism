import { getComponents, getReportSchema, readError } from '../../../shared/api';
import type { Schema } from '../model/schema';

export async function reportSchema(signal: AbortSignal) {
  const [components, schema] = await Promise.all([
    getComponents({ signal }),
    getReportSchema({ signal, parseAs: 'json' }),
  ]);
  if (!components.data?.length)
    throw components.data ? new Error('В каталоге нет компонентов.') : readError(components);
  if (!schema.data) throw readError(schema);
  return { catalog: components.data, schema: schema.data as Schema };
}
