import {
  apiError,
  readError,
  getRecipientAccess,
  getCronAccess,
  getChatAccess,
  getAlertRuleAccess,
  getScriptAccess,
  setRecipientAccess,
  setCronAccess,
  setChatAccess,
  setAlertRuleAccess,
  setScriptAccess,
  getConnectionAccess,
  setConnectionAccess,
  getSecretAccess,
  setSecretAccess,
  type ObjectAccessWrite,
} from '../../../shared/api';

const getters = {
  script: getScriptAccess,
  secret: getSecretAccess,
  recipient: getRecipientAccess,
  chat: getChatAccess,
  cron: getCronAccess,
  'alert-rule': getAlertRuleAccess,
};
const setters = {
  script: setScriptAccess,
  secret: setSecretAccess,
  recipient: setRecipientAccess,
  chat: setChatAccess,
  cron: setCronAccess,
  'alert-rule': setAlertRuleAccess,
};
export type Resource = keyof typeof getters | 'connection';
export type Failure = ReturnType<typeof apiError>;

export async function readAccess(resource: Resource, id: string, signal: AbortSignal) {
  const result =
    resource === 'connection'
      ? await getConnectionAccess({ path: { connection_id: id }, signal })
      : await getters[resource]({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag) throw new Error('Сервер не вернул версию доступа.');
  const { owner_id, owner, groups, everyone, group_ids, available_groups, available_owners } =
    result.data;
  return {
    etag,
    values: { owner_id, owner, groups, everyone, group_ids },
    available_groups,
    available_owners,
  };
}

export async function saveAccess(
  resource: Resource,
  id: string,
  etag: string,
  body: ObjectAccessWrite,
) {
  const headers = { 'If-Match': etag };
  const result =
    resource === 'connection'
      ? await setConnectionAccess({ path: { connection_id: id }, headers, body })
      : await setters[resource]({ path: { id }, headers, body });
  if (result.response?.status !== 204) throw apiError({ ...result, error: result.error });
}
