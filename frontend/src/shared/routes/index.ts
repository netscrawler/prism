import { createContext, useContext, useLayoutEffect, useReducer, type RefObject } from 'react';
import { generatePath, matchPath } from 'react-router';

export const PageErrorContext = createContext<(title?: string) => void>(() => {});

// Только для ошибок, заменяющих страницу целиком, без текста ответа и имени объекта.
export function usePageError(error: Error | null | undefined | false, denied = false) {
  const setTitle = useContext(PageErrorContext);
  const status = error && 'status' in error ? error.status : undefined;
  const title =
    denied || status === 403 || status === 404
      ? 'Объект недоступен'
      : error
        ? 'Ошибка загрузки'
        : undefined;
  useLayoutEffect(() => {
    if (!title) return;
    setTitle(title);
    return () => setTitle();
  }, [setTitle, title]);
}

export const UnsavedResourceContext = createContext<[string, (resource: string) => void]>([
  '',
  () => {},
]);

// В неконтролируемых формах сверяем поля после отрисовки, включая добавленные и удалённые строки.
export function useUnsavedForm(
  form: RefObject<HTMLFormElement | null>,
  resource: string,
  changed: (form: HTMLFormElement) => boolean,
) {
  const [, setResource] = useContext(UnsavedResourceContext);
  const [, refresh] = useReducer((n: number) => n + 1, 0);
  useLayoutEffect(() => {
    setResource(form.current && changed(form.current) ? resource : '');
  });
  useLayoutEffect(() => () => setResource(''), [setResource]);
  return refresh;
}

const sections = [
  'connections',
  'secrets',
  'scripts',
  'recipients',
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
  '/profile/tokens',
  '/password',
  '/dashboards',
  '/dashboards/:id',
  '/exploration',
  '/datasets',
  '/datasets/new',
  '/datasets/:id',
  '/datasets/:id/edit',
  '/datasets/:id/parameters',
  '/datasets/:id/data',
  '/datasets/:id/refresh',
  '/datasets/:id/dependencies',
  '/datasets/:id/history',
  '/datasets/:id/runs',
  '/datasets/:id/access',
  '/reports',
  '/reports?archived=true',
  '/reports/new',
  '/reports/:id',
  '/reports/:id/dashboards/:node',
  '/reports/:id/dashboards/:node/versions',
  '/reports/:id/dashboards/:node/versions/:runId',
  '/reports/:id/edit',
  '/reports/:id/versions',
  '/reports/:id/versions/:version',
  '/reports/:id/access',
  '/reports/:id/links',
  '/runs',
  '/runs/:id',
  ...sections.flatMap((section) => [`/${section}`, `/${section}/new`, `/${section}/:id`] as const),
  '/chats',
  '/chats/:id',
  '/integrations',
  '/audit',
  '/system',
] as const;

export type Path = (typeof paths)[number];

const dynamic = paths.filter((path) => path.includes(':'));
const uuidCards: Path[] = [
  '/dashboards/:id',
  '/datasets/:id',
  '/datasets/:id/edit',
  '/datasets/:id/parameters',
  '/datasets/:id/data',
  '/datasets/:id/refresh',
  '/datasets/:id/dependencies',
  '/datasets/:id/history',
  '/datasets/:id/runs',
  '/datasets/:id/access',
  '/alert-rules/:id',
  '/crons/:id',
  '/chats/:id',
  '/recipients/:id',
  '/users/:id',
  '/groups/:id',
  '/ldap-mappings/:id',
];
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
function validId(value: string) {
  return uuid.test(value) || /^[0-9]+$/.test(value);
}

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
      (uuidCards.includes(pattern) ? uuid.test(objectId) : validId(objectId)) &&
      (!runId || validId(runId)) &&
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

export function editorLink(id: string, target?: 'json' | { node: string }) {
  const path = linkTo('/reports/:id/edit', { id });
  if (!target) return path;
  if (target === 'json') return path + '?view=json';
  return path + '?' + new URLSearchParams({ view: 'graph', node_id: target.node });
}

export function isReportPath(path: unknown): path is string {
  const pattern = routePattern(path);
  return (
    pattern === '/reports/:id' ||
    pattern === '/reports/:id/dashboards/:node' ||
    pattern === '/reports/:id/dashboards/:node/versions' ||
    pattern === '/reports/:id/dashboards/:node/versions/:runId'
  );
}

export function reportReturnPath(id: string, path: unknown) {
  return isReportPath(path) && path.split('/')[2] === id ? path : linkTo('/reports/:id', { id });
}

export function datasetDraftId(pathname: string) {
  return /^\/datasets\/([^/]+)\/(edit|parameters|refresh)$/.exec(pathname)?.[1];
}
