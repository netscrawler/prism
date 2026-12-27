import {
  apiError,
  checkIntegration,
  getIntegration,
  readError,
  updateIntegration,
  type IntegrationInputWritable,
  type IntegrationState,
  type UpdateIntegrationData,
} from '../../../shared/api';

export type Channel = UpdateIntegrationData['path']['channel'];
export type Snapshot = { state: IntegrationState; etag: string };

function snapshot(result: {
  data?: IntegrationState;
  response?: Response;
  error?: unknown;
}): Snapshot {
  const etag = result.response?.headers.get('ETag');
  const state = result.data;
  if (
    !state ||
    !etag ||
    !Number.isSafeInteger(state.revision) ||
    ![state.active, state.pending].every(
      (value) =>
        value === null ||
        (typeof value?.enabled === 'boolean' && typeof value.has_password === 'boolean'),
    )
  ) {
    throw readError({ error: result.error, response: result.response });
  }
  return { state, etag };
}

export async function readSettings(channel: Channel, signal: AbortSignal) {
  return snapshot(await getIntegration({ path: { channel }, signal }));
}

export async function submitSettings(
  channel: Channel,
  etag: string,
  body: IntegrationInputWritable,
  save: boolean,
) {
  const options = { path: { channel }, headers: { 'If-Match': etag }, body };
  if (save) {
    const result = await updateIntegration(options);
    if (!result.data) throw apiError(result);
    return snapshot(result);
  }
  const result = await checkIntegration(options);
  if (body.enabled && (channel === 'telegram' || channel === 'max')) {
    if (result.response?.status === 200 && result.data?.bot_id) return result.data;
  } else if (result.response?.status === 204) return;
  throw apiError(result);
}
