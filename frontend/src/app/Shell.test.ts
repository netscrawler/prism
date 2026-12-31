import { describe, expect, it, vi } from 'vitest';
import { saveMessage } from '../entities/report-draft';
import type { Me } from '../shared/api';
import { paths, linkTo, reportReturnPath, routePattern } from '../shared/routes';
import { permittedPage } from './Router';
import { retryURL } from './pageModules';
import { pageModules, isShellPath, sessionPage, sessionReturnPath } from './sessionRoutes';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

describe('маршруты оболочки F01', () => {
  it.each(['/', '/reports/42', '/reports/42/'])('открывает %s', (pathname) => {
    expect(isShellPath(pathname)).toBe(true);
  });

  it.each(['/unknown', '/reports/foo.js', '/reports/abc/edit'])(
    'показывает 404 для %s',
    (pathname) => {
      expect(isShellPath(pathname)).toBe(false);
    },
  );
});

const local: Me = {
  id: 'editor',
  login: 'editor',
  display_name: '',
  email: '',
  source: 'local',
  role: 'editor',
  permissions: [],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};

it('допускает загрузку содержимого профиля только в полной сессии', () => {
  expect(sessionPage('/profile', { status: 'checking' })).toBe('checking');
  expect(sessionPage('/profile', { status: 'unavailable' })).toBe('unavailable');
  expect(sessionPage('/profile', { status: 'guest' })).toBe('login');
  expect(
    sessionPage('/profile', { status: 'restricted', me: { ...local, must_change_password: true } }),
  ).toBe('password');
  expect(sessionPage('/profile', { status: 'authenticated', me: local })).toBe('profile');
});

it('показывает вход на закладке отчёта, а в полной сессии открывает отчёт', () => {
  expect(sessionPage('/reports/42', { status: 'guest' })).toBe('login');
  expect(sessionPage('/reports/42', { status: 'authenticated', me: local })).toBe('report');
  expect(sessionPage('/', { status: 'authenticated', me: local })).toBe('home');
  expect(sessionPage('/', { status: 'restricted', me: local })).toBe('password');
  expect(sessionReturnPath('/', local)).toBe('/');
});

it('открывает личное исследование зрителя после входа', () => {
  const me = { ...local, role: 'viewer' } as const;
  expect(sessionPage('/exploration', { status: 'guest' })).toBe('login');
  expect(sessionReturnPath('/exploration', me)).toBe('/exploration');
  expect(sessionPage('/exploration', { status: 'authenticated', me })).toBe('exploration');
});

it.each(['/dashboards', '/dashboards/00000000-0000-4000-8000-000000000002'])(
  'возвращает зрителя на %s после входа',
  (path) => {
    const me = { ...local, role: 'viewer' } as const;
    expect(sessionPage(path, { status: 'guest' })).toBe('login');
    expect(sessionPage(path, { status: 'authenticated', me })).toBe('dashboards');
    expect(sessionReturnPath(path, me)).toBe(path);
  },
);

it('создание набора доступно только авторам', () => {
  expect(sessionReturnPath('/datasets/new', local)).toBe('/datasets/new');
  expect(sessionReturnPath('/datasets/new', { ...local, role: 'viewer' })).toBeUndefined();
});

it.each([
  '/datasets',
  '/datasets/00000000-0000-4000-8000-000000000002/edit',
  '/datasets/00000000-0000-4000-8000-000000000002',
  '/datasets/00000000-0000-4000-8000-000000000002/parameters',
  '/datasets/00000000-0000-4000-8000-000000000002/data',
  '/datasets/00000000-0000-4000-8000-000000000002/refresh',
  '/datasets/00000000-0000-4000-8000-000000000002/dependencies',
  '/datasets/00000000-0000-4000-8000-000000000002/history',
  '/datasets/00000000-0000-4000-8000-000000000002/runs',
  '/datasets/00000000-0000-4000-8000-000000000002/access',
])('открывает %s всем вошедшим', (path) => {
  expect(sessionPage(path, { status: 'guest' })).toBe('login');
  expect(sessionPage(path, { status: 'authenticated', me: { ...local, role: 'viewer' } })).toBe(
    'datasets',
  );
  expect(sessionReturnPath(path, local)).toBe(path);
});

it.each([
  ['/reports/new', 'edit_reports'],
  ['/reports/42/access', 'report_access'],
  ['/crons', 'crons'],
  ['/crons/00000000-0000-4000-8000-000000000002', 'crons'],
  ['/alert-rules', 'alert-rules'],
  ['/alert-rules/00000000-0000-4000-8000-000000000002', 'alert-rules'],
  ['/reports/42/links', 'report_access'],
  ['/reports/42/edit', 'edit_reports'],
  ['/reports/42/versions', 'versions'],
  ['/reports/42/versions/3', 'versions'],
])('ограничивает %s по роли', (path, page) => {
  expect(sessionPage(path, { status: 'guest' })).toBe('login');
  expect(sessionPage(path, { status: 'authenticated', me: local })).toBe(page);
  expect(sessionPage(path, { status: 'authenticated', me: { ...local, role: 'admin' } })).toBe(
    page,
  );
  expect(sessionPage(path, { status: 'authenticated', me: { ...local, role: 'viewer' } })).toBe(
    'redirect',
  );
  expect(sessionReturnPath(path, local)).toBe(path);
  expect(sessionReturnPath(path, { ...local, role: 'viewer' })).toBeUndefined();
});
it('открывает страницу пароля для local и AD', () => {
  expect(sessionPage('/password', { status: 'authenticated', me: local })).toBe('password');
  expect(
    sessionPage('/password', { status: 'authenticated', me: { ...local, source: 'ldap' } }),
  ).toBe('password');
});

it('принимает профиль как действующую цель возврата', () => {
  expect(sessionReturnPath('/profile', local)).toBe('/profile');
});

it.each([
  undefined,
  '//outside.test/profile',
  'https://cabinet.test/profile',
  '/\\outside.test',
  '/profile\n',
  '/profile?password=secret',
  '/profile#secret',
  '/login',
])('отклоняет недопустимую цель %s', (path) => {
  expect(sessionReturnPath(path, local)).toBeUndefined();
});

it('строит и распознаёт каждый путь UI-02 с приоритетом статических адресов', () => {
  const params = {
    id: '00000000-0000-0000-0000-000000000001',
    node: 'sla_2',
    runId: '42',
    version: '3',
  };
  for (const pattern of paths) {
    expect(routePattern(linkTo(pattern, params))).toBe(pattern);
  }
  expect(routePattern('/reports/new')).toBe('/reports/new');
  expect(routePattern('/connections/new')).toBe('/connections/new');
  const snapshot = '/reports/42/dashboards/sla_2/versions/15';
  expect(reportReturnPath('42', snapshot)).toBe(snapshot);
  expect(reportReturnPath('43', snapshot)).toBe('/reports/43');
  expect(reportReturnPath('42', '/reports/42/edit')).toBe('/reports/42');
  expect(routePattern('/reports/42/dashboards/sla_2/versions/15')).toBe(
    '/reports/:id/dashboards/:node/versions/:runId',
  );
  expect(() => linkTo('/reports/:id', { id: 'new' })).toThrow();
  expect(() => linkTo('/reports/:id', { id: '../login' })).toThrow();
});

it('сверяет прямой путь и возврат с актуальными правами и подключёнными страницами', () => {
  expect(sessionReturnPath('/password', local)).toBe('/password');
  expect(sessionReturnPath('/password', { ...local, source: 'ldap' })).toBe('/password');
  expect(sessionReturnPath('/profile', { ...local, must_change_password: true })).toBeUndefined();
  const links = [
    { path: '/reports/:id', label: 'Отчёт', action: 'reports' },
    { path: '/reports/new', label: 'Создать', action: 'edit_reports' },
  ] as const;
  expect(permittedPage('/reports/new', local, links)).toBe(links[1]);
  expect(permittedPage('/reports/new', { ...local, role: 'viewer' }, links)).toBeUndefined();
});

it.each([
  '//example.org/profile',
  '/%2fprofile',
  '/dashboards/42',
  '/dashboards/new',
  '/datasets/42',
  '/datasets/42/parameters',
  '/datasets/42/data',
  '/datasets/42/refresh',
  '/datasets/42/dependencies',
  '/datasets/42/history',
  '/datasets/42/runs',
  '/datasets/42/access',
  '/reports/42%2Fedit',
  '/reports/42/../profile',
  '/profile//',
  '/reports/42/dashboards/a-b',
  '/reports/42/dashboards/a-b/versions',
  '/reports/42/versions/0',
  '/ldap-tombstones',
  '/ldap-tombstones/42',
  '/ldap-mappings/42',
  '/groups/42',
  '/users/42',
  '/users/42/extra',
  '/reports?archived=true&token=x',
  '/reports/42/dashboards/%252f',
  '/reports/42/dashboards/name/versions/',
])('исключает адрес вне карты %s', (path) => {
  expect(routePattern(path)).toBeUndefined();
});

it('сохраняет закладки и ограничивает архив по роли', () => {
  const viewer = { ...local, role: 'viewer' } as const;
  for (const path of [
    '/reports',
    '/reports/42',
    '/reports/42/',
    '/reports/42/dashboards/sla',
    '/reports/42/dashboards/sla/versions',
  ]) {
    expect(sessionReturnPath(path, viewer)).toBe(path);
  }
  const archive = '/reports?archived=true';
  expect(sessionReturnPath(archive, viewer)).toBeUndefined();
  expect(sessionReturnPath(archive, local)).toBe(archive);
  expect(sessionPage(archive, { status: 'authenticated', me: local })).toBe('catalog');
});

it.each([
  '/users',
  '/users/new',
  '/users/00000000-0000-4000-8000-000000000002',
  '/groups',
  '/ldap-mappings',
  '/ldap-mappings/new',
  '/ldap-mappings/00000000-0000-4000-8000-000000000002',
  '/integrations',
  '/audit',
  '/system',
  '/groups/new',
  '/groups/00000000-0000-4000-8000-000000000002',
])('возвращает на %s только администратора', (path) => {
  const admin = { ...local, role: 'admin' } as const;
  expect(sessionPage(path, { status: 'guest' })).toBe('login');
  expect(sessionPage(path, { status: 'authenticated', me: admin })).toBe(path.split('/')[1]);
  expect(sessionReturnPath(path, admin)).toBe(path);
  for (const role of ['viewer', 'editor'] as const) {
    const me = { ...local, role };
    expect(sessionPage(path, { status: 'authenticated', me })).toBe('redirect');
    expect(sessionReturnPath(path, me)).toBeUndefined();
  }
});

it('при повторе меняет адрес модуля и его зависимостей, учитывает доступ и вложенные экраны', () => {
  const session = { status: 'authenticated', me: local } as const;
  expect(pageModules('/recipients', session)).toEqual(['recipients']);
  expect(pageModules('/users', session)).toEqual([]);
  expect(pageModules('/datasets/new', session)).toEqual(['datasets', 'report-editor']);
  expect(pageModules('/runs/42', session)).toEqual(['run-details']);
  for (const n of [1, 2]) {
    const url = new URL(retryURL('/assets/home-abc.js', n), location.href);
    expect(new URL('./dep-abc.js', url).pathname).toBe('/assets/retry-' + n + '/dep-abc.js');
  }
});

it('при отзыве права различает отправленную версию и последующий ввод', () => {
  expect(saveMessage('saved', true)).toContain('Последующие изменения не сохранены');
  expect(saveMessage('saved', false)).not.toContain('Последующие');
  expect(saveMessage('unknown', true)).toContain('Неизвестно');
  expect(saveMessage('rejected', true)).toBe('Изменения не сохранены.');
  expect(saveMessage(undefined, false)).toBe('');
});
