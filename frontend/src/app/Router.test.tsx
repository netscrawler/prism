import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { createMemoryRouter, RouterProvider, useLocation } from 'react-router';
import { expect, it, vi } from 'vitest';
import { createSession, useListReturn } from '../entities/session';
import type { Me } from '../shared/api';
import { workMenu, accountMenu, NotFound, permittedPage } from './Router';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const editor: Me = {
  id: 'editor',
  login: 'editor',
  display_name: '',
  email: '',
  source: 'local',
  role: 'editor',
  permissions: [],
  groups: ['Аналитика'],
  must_change_password: false,
  telegram_linked: false,
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};

const pages = [
  { path: '/reports', label: 'Каталог', action: 'reports' },
  { path: '/reports/:id/dashboards/:node', label: 'Дашборд', action: 'reports' },
  { path: '/reports/:id/edit', label: 'Схема', action: 'edit_reports' },
] as const;

it('связывает положение списка с записью истории и сбрасывает при отзыве доступа', async () => {
  const queries = new QueryClient();
  const session = createSession(queries);
  session.replace(editor);
  const read = vi.fn();
  let list!: ReturnType<typeof useListReturn<string>>;

  function Fixture() {
    const { pathname } = useLocation();
    const state = session.getState();
    list = useListReturn<string>(session.getVersion(), state.status === 'authenticated');
    if (state.status !== 'authenticated') return null;
    const page = permittedPage(pathname, state.me, pages);
    if (!page) return <NotFound />;
    if (page.path === '/reports') return page.label;
    read(pathname);
    return <iframe title={page.label} />;
  }

  const dashboard = '/reports/42/dashboards/sla';
  const router = createMemoryRouter([{ path: '*', Component: Fixture }], {
    initialEntries: [dashboard],
  });
  const render = () =>
    renderToStaticMarkup(
      <QueryClientProvider client={queries}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
  expect(render()).toContain('Дашборд');
  await router.navigate('/reports');
  expect(render()).toContain('Каталог');
  vi.stubGlobal('window', { scrollY: 235 });
  list.remember('row-42', 'внутренний фильтр', 3);
  expect(router.state.location.state).toBeNull();
  await router.navigate('/reports/42/edit');
  expect(render()).toContain('Схема');
  expect(list.saved).toBeUndefined();
  await router.navigate(-1);
  render();
  expect(list.saved).toEqual({
    filters: 'внутренний фильтр',
    page: 3,
    scrollY: 235,
    focusId: 'row-42',
  });
  await router.navigate(1);
  expect(render()).toContain('iframe');
  read.mockClear();
  const old = session.getVersion();
  session.suspend();
  expect(render()).toBe('');
  const viewer: Me = { ...editor, groups: [], role: 'viewer' };
  session.replace(viewer);
  const fetchMe = vi.spyOn(globalThis, 'fetch').mockResolvedValue(Response.json(viewer));
  try {
    expect(session.replace(editor, old)).toBe(false);
    await session.check();
    expect(session.getState().status).toBe('authenticated');
  } finally {
    fetchMe.mockRestore();
  }
  const hidden = render();
  expect(hidden).toContain('Страница не найдена');
  expect(hidden).not.toContain('Схема');
  expect(hidden).not.toContain('iframe');
  await router.navigate(-1);
  render();
  expect(list.saved).toBeUndefined();
  await router.navigate(1);
  expect(render()).toBe(hidden);
  await router.navigate('/reports/404');
  expect(render()).toBe(hidden);
  expect(read).not.toHaveBeenCalled();
  router.dispose();
  session.stop();
  vi.unstubAllGlobals();
});

it.each(['/secrets', '/scripts'])('проверяет доступ к чтению и созданию в %s', (section) => {
  for (const path of [section, section + '/42']) {
    expect(permittedPage(path, editor)?.action).toBe('read_resources');
    expect(permittedPage(path, { ...editor, role: 'viewer' })).toBeUndefined();
  }
  const creation = section === '/scripts' ? 'read_resources' : 'manage_resources';
  expect(permittedPage(section + '/new', editor)?.action).toBe(
    section === '/scripts' ? creation : undefined,
  );
  expect(permittedPage(section + '/new', { ...editor, role: 'admin' })?.action).toBe(creation);
  expect(permittedPage(section + '/new', { ...editor, role: 'viewer' })).toBeUndefined();
});

it.each(['chats', 'recipients', 'crons', 'alert-rules'])(
  'проверяет доступ к просмотру и созданию в %s',
  (section) => {
    const action = section === 'chats' ? undefined : 'manage_delivery';
    expect(permittedPage(`/${section}`, editor)?.action).toBe('read_delivery');
    expect(permittedPage(`/${section}/123`, editor)).toBeUndefined();
    expect(permittedPage(`/${section}/00000000-0000-4000-8000-000000000002`, editor)?.action).toBe(
      'read_delivery',
    );
    expect(permittedPage(`/${section}`, { ...editor, role: 'viewer' })).toBeUndefined();
    expect(permittedPage(`/${section}/new`, editor)).toBeUndefined();
    expect(
      permittedPage(`/${section}/new`, { ...editor, permissions: ['manage_delivery'] })?.action,
    ).toBe(action);
    expect(permittedPage(`/${section}/new`, { ...editor, role: 'admin' })?.action).toBe(action);
  },
);

it.each([
  '/users',
  '/users/new',
  '/users/00000000-0000-4000-8000-000000000002',
  '/groups',
  '/ldap-mappings',
  '/ldap-mappings/new',
  '/connections',
  '/connections/new',
  '/connections/00000000-0000-4000-8000-000000000002',
  '/ldap-mappings/00000000-0000-4000-8000-000000000002',
  '/audit',
  '/system',
  '/groups/new',
  '/groups/00000000-0000-4000-8000-000000000002',
])('открывает %s только с правом администрирования', (path) => {
  expect(permittedPage(path, { ...editor, role: 'admin' })?.action).toBe('administration');
  expect(permittedPage(path, editor)).toBeUndefined();
  expect(permittedPage(path, { ...editor, role: 'viewer' })).toBeUndefined();
});

it('исключает страницу запретов даже для администратора', () => {
  expect(permittedPage('/ldap-tombstones', { ...editor, role: 'admin' })).toBeUndefined();
});

it('пункты меню открывают зарегистрированные страницы с теми же правами', () => {
  const admin = { ...editor, role: 'admin' } as const;
  for (const { items } of [...workMenu, ...accountMenu]) {
    for (const item of items) {
      expect(permittedPage(item.path, admin)).toEqual(item);
    }
  }
});
