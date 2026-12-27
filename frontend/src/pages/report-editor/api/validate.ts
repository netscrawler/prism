import { reportHeaders } from '../../../entities/report-draft';
import { apiError, readError, validateNewReport, validateReport } from '../../../shared/api';

export async function validate(
  id: string | undefined,
  text: string,
  signal: AbortSignal,
  connectionDraft?: string,
) {
  const options = {
    headers: reportHeaders(undefined, connectionDraft),
    signal,
    body: { dsl: { schema_version: 2 as const } },
    bodySerializer: () => `{"dsl":${text}}`,
  };
  const result = id
    ? await validateReport({ ...options, path: { id } })
    : await validateNewReport(options);
  if (result.response?.ok && result.data?.valid === true) return null;
  const failure = apiError(result);
  return {
    ...failure,
    message: failure.status === 429 ? readError(result).message : failure.message,
    fields: failure.fields.slice(0, 100),
    truncated: failure.truncated || failure.fields.length > 100,
  };
}
