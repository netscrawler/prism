import {
  listConnections,
  listSecrets,
  readError,
  type Connection,
  type SecretMetadata,
} from '../../../shared/api';

// URL нормализует стандартные порты, а сервер сравнивает их исходную запись.
function ascii(host: string) {
  if (/^[\x20-\x7e]+$/.test(host)) return host.toLowerCase();
  const url = URL.parse('https://' + host);
  return url?.hostname;
}

export function targetHost(address: string) {
  const match = /^https?:\/\/(\[[^\]]+\]|[^\s:@/?#\\%]+)(:\d+)?(?:[/?#]|$)/i.exec(address);
  if (!match || !URL.canParse(address)) return;
  const name = ascii(match[1]!);
  if (!name) return;
  return { host: name + (match[2] ?? ''), hostname: name.replace(/^\[|\]$/g, '') };
}

export function matchesHost(host: string, target: ReturnType<typeof targetHost>) {
  if (!target || !host) return false;
  const port =
    host.includes(']') || host.indexOf(':') === host.lastIndexOf(':')
      ? host.match(/:\d+$/)?.[0]
      : undefined;
  const name = ascii(port ? host.slice(0, -port.length) : host);
  return !!name && (name + (port ?? '') === target.host || (!port && name === target.hostname));
}

async function pages<T>(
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

export async function httpReferences(named: boolean, signal: AbortSignal) {
  const [secrets, connections] = await Promise.all([
    pages<SecretMetadata>((query) => listSecrets({ query, signal })),
    named
      ? pages<Connection>((query) => listConnections({ query: { ...query, kind: 'http' }, signal }))
      : [],
  ]);
  return {
    secrets: secrets.map(({ name, host }) => ({ name, host })),
    hosts: new Map(
      connections
        .filter((c) => c.kind === 'http')
        .map(({ name, properties }) => [
          name,
          typeof properties.base_url === 'string' ? targetHost(properties.base_url) : undefined,
        ]),
    ),
  };
}
