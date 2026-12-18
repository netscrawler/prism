import { describe, expect, it } from 'vitest';
import type { Me } from '../shared/api';
import { isShellPath, sessionPage, sessionReturnPath } from './sessionRoutes';

describe('маршруты оболочки F01', () => {
  it.each(['/', '/reports/42', '/reports/42/'])('открывает %s', (pathname) => {
    expect(isShellPath(pathname)).toBe(true);
  });

  it.each(['/unknown', '/reports/foo.js', '/reports/42/edit'])('показывает 404 для %s', (pathname) => {
    expect(isShellPath(pathname)).toBe(false);
  });
});

const local: Me = {
  id: 'editor', login: 'editor', display_name: '', email: '', source: 'local', role: 'editor',
  permissions: [], groups: [], must_change_password: false,
  telegram_linked: false, csrf_token: 'csrf', report_timezone: 'Europe/Moscow',
};

it('допускает загрузку содержимого профиля только в полной сессии', () => {
  expect(sessionPage('/profile', { status: 'checking' })).toBe('checking');
  expect(sessionPage('/profile', { status: 'unavailable' })).toBe('unavailable');
  expect(sessionPage('/profile', { status: 'guest' })).toBe('login');
  expect(sessionPage('/profile', { status: 'restricted', me: { ...local, must_change_password: true } })).toBe('password');
  expect(sessionPage('/profile', { status: 'authenticated', me: local })).toBe('profile');
});

it('показывает вход на закладке отчёта, а в полной сессии открывает профиль до появления отчётов', () => {
  expect(sessionPage('/reports/42', { status: 'guest' })).toBe('login');
  expect(sessionPage('/reports/42', { status: 'authenticated', me: local })).toBe('redirect');
  expect(sessionPage('/', { status: 'authenticated', me: local })).toBe('redirect');
});

it('пускает в локальную смену пароля только local', () => {
  expect(sessionPage('/password', { status: 'authenticated', me: local })).toBe('password');
  expect(sessionPage('/password', { status: 'authenticated', me: { ...local, source: 'ldap' } })).toBe('redirect');
});

it('принимает профиль как действующую цель возврата', () => {
  expect(sessionReturnPath('/profile')).toBe('/profile');
});

it.each([
  undefined, '//outside.test/profile', 'https://cabinet.test/profile', '/\\outside.test',
  '/profile\n', '/profile?password=secret', '/profile#secret', '/login', '/reports/42',
])('отклоняет недопустимую цель %s', (path) => {
  expect(sessionReturnPath(path)).toBeUndefined();
});
