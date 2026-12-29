import {
  approveDatasetConnection,
  listConnections,
  pages,
  readError,
  revokeDatasetConnection,
  type Connection,
} from '../../../shared/api';

export function availableConnections(admin: boolean, signal: AbortSignal) {
  return pages<Connection>((query) =>
    listConnections({ query: { ...query, mine: admin ? undefined : true }, signal }),
  );
}

export async function changeConsent(
  id: string,
  connection_id: string,
  etag: string,
  action: 'publish' | 'write' | 'revoke',
) {
  const path = { id, connection_id };
  const result =
    action === 'revoke'
      ? await revokeDatasetConnection({ path })
      : await approveDatasetConnection({
          path,
          headers: { 'If-Match': etag },
          query: action === 'write' ? { write: true } : undefined,
        });
  if (result.response?.status !== 204) throw readError(result);
  return action;
}
