import { readBase, reportHeaders, type Draft } from '../../../entities/report-draft';
import { apiError, createReport, saveReport } from '../../../shared/api';

export async function write(
  { base, text, connectionDraft }: Draft,
  comment: string,
  signal: AbortSignal,
) {
  const { id, etag } = base;
  const headers = reportHeaders(undefined, connectionDraft);
  const options = {
    headers,
    signal,
    parseAs: 'stream' as const,
    body: { dsl: { schema_version: 2 as const } },
    bodySerializer: () =>
      `{"dsl":${text}${comment ? ',"comment":' + JSON.stringify(comment) : ''}}`,
  };
  if (id && !etag) throw new Error('Не удалось определить ревизию отчёта.');
  const result =
    id && etag
      ? await saveReport({ ...options, path: { id }, headers: { ...headers, 'If-Match': etag } })
      : await createReport(options);
  if (!result.response?.ok) throw apiError(result);
  try {
    return await readBase(result.response, id);
  } catch (error) {
    throw apiError({ error });
  }
}
