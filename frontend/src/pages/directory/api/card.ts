import {
  apiError,
  createLdapMapping,
  deleteLdapMapping,
  getLdapMapping,
  listLdapMappings,
  pages,
  readError,
  saveLdapMapping,
  type LdapMapping,
  type LdapMappingInput,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export function targetValue(rule: LdapMappingInput) {
  if (rule.kind === 'role') return rule.role ?? '';
  if (rule.kind === 'permission') return rule.permission ?? '';
  return rule.access_group_id ?? '';
}

export function mappingInput(guid: string, target: string): LdapMappingInput {
  const ad_group_guid = guid.trim().toLowerCase();
  if (target === 'admin' || target === 'editor' || target === 'viewer')
    return { ad_group_guid, kind: 'role', role: target };
  if (target === 'manage_delivery' || target === 'publish_reports')
    return { ad_group_guid, kind: 'permission', permission: target };
  return { ad_group_guid, kind: 'access_group', access_group_id: target };
}

export async function readMapping(id: string, signal: AbortSignal) {
  const result = await getLdapMapping({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag || result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить версию сопоставления.');
  return { rule: result.data, etag };
}
export type Target = Awaited<ReturnType<typeof readMapping>>;

export async function findMappings(input: LdapMappingInput, signal: AbortSignal) {
  const rows = await pages<LdapMapping>((query) => listLdapMappings({ query, signal }));
  return rows
    .filter(
      (row) =>
        row.ad_group_guid.toLowerCase() === input.ad_group_guid &&
        row.kind === input.kind &&
        targetValue(row) === targetValue(input),
    )
    .map((row) => row.id);
}

function mutation({ rule, etag }: Target) {
  return { path: { id: rule.id }, headers: { 'If-Match': etag } };
}
export async function writeMapping(body: LdapMappingInput, base?: Target) {
  const result = base
    ? await saveLdapMapping({ ...mutation(base), body })
    : await createLdapMapping({ body });
  if (!result.response?.ok) throw apiError(result);
  if (
    !result.data ||
    routePattern('/ldap-mappings/' + result.data.id) !== '/ldap-mappings/:id' ||
    (base && result.data.id !== base.rule.id)
  )
    throw apiError({ error: undefined });
  return result.data.id;
}
export async function removeMapping(base: Target) {
  const result = await deleteLdapMapping(mutation(base));
  if (result.response?.status !== 204) throw apiError(result);
}
