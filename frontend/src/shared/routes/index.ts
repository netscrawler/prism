import { createContext } from 'react';
import { generatePath, matchPath } from 'react-router';

export const UnsavedScriptContext = createContext<[boolean, (dirty: boolean) => void]>([
  false,
  () => {},
]);

const sections = [
  'connections',
  'secrets',
  'scripts',
  'recipients',
  'chats',
  'crons',
  'alert-rules',
  'users',
  'groups',
  'ldap-mappings',
] as const;

export const paths = [
  '/',
  '/login',
  '/profile',
  '/password',
  '/reports',
  '/reports?archived=true',
  '/reports/new',
  '/reports/:id',
  '/reports/:id/dashboards/:node',
  '/reports/:id/dashboards/:node/versions/:runId',
  '/reports/:id/edit',
  '/reports/:id/versions',
  '/reports/:id/versions/:version',
  '/reports/:id/access',
  '/reports/:id/links',
  '/runs',
  '/runs/:id',
  ...sections.flatMap((section) => [`/${section}`, `/${section}/new`, `/${section}/:id`] as const),
  '/ldap-tombstones',
  '/audit',
  '/system',
] as const;

export type Path = (typeof paths)[number];

const dynamic = paths.filter((path) => path.includes(':'));
const id = /^(?:[0-9]+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/i;

export function routePattern(path: unknown): Path | undefined {
  if (typeof path !== 'string') return;
  const fixed = paths.find((pattern) => pattern === path && !pattern.includes(':'));
  if (fixed) return fixed;
  if (path.endsWith('/') && !/^\/reports\/[^/]+\/$/.test(path)) return;
  for (const pattern of dynamic) {
    const match = matchPath({ path: pattern, caseSensitive: true }, path);
    if (!match) continue;
    const { id: objectId, runId, node, version } = match.params;
    if (
      objectId &&
      id.test(objectId) &&
      (!runId || id.test(runId)) &&
      (!node || /^[a-z0-9_]{1,64}$/.test(node)) &&
      (!version || /^[1-9][0-9]*$/.test(version))
    )
      return pattern;
  }
}

export function linkTo(pattern: Path, params: Record<string, string> = {}) {
  const path = generatePath(pattern, params);
  if (routePattern(path) !== pattern) throw new Error('Недопустимый адрес страницы');
  return path;
}

export function isReportPath(path: unknown): path is string {
  const pattern = routePattern(path);
  return (
    pattern === '/reports/:id' ||
    pattern === '/reports/:id/dashboards/:node' ||
    pattern === '/reports/:id/dashboards/:node/versions/:runId'
  );
}
