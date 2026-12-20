import { expect, it } from 'vitest';
import type { User } from '../../../shared/api';
import { changes, issuesFor, losesPublication, mergeChanges, values, update } from './form';

const user: User = {
  id: '1',
  login: 'boris',
  display_name: 'Борис',
  email: '',
  role: 'admin',
  source: 'local',
  permissions: ['manage_delivery', 'publish_reports'],
  groups: [{ id: '2', name: 'Смена' }],
  disabled: true,
  locked: false,
  telegram_linked: false,
  last_login_at: null,
  created_at: '',
  revision: 1,
};
it('отправляет только изменяемые поля, сохранённый статус и явные полномочия редактора', () => {
  const input = values(user);
  expect(update(input, user)).toEqual({
    display_name: 'Борис',
    email: '',
    role: 'admin',
    permissions: [],
    groups: ['2'],
    disabled: true,
  });
  expect(losesPublication(user, { ...input, role: 'editor' })).toBe(true);
  expect(
    losesPublication(user, { ...input, role: 'editor', permissions: ['publish_reports'] }),
  ).toBe(false);
  expect(
    update({ ...input, role: 'viewer', permissions: ['publish_reports'] }, user).permissions,
  ).toEqual([]);
});
it('переносит только правки формы и учитывает новую роль на сервере', () => {
  const base = values(user);
  const current = values({ ...user, role: 'editor', groups: [] });
  const input = { ...base, email: 'b@example.org' };
  expect(mergeChanges(base, input, current)).toEqual({ ...current, email: input.email });
  expect(changes(current, { ...current, permissions: [...current.permissions].reverse() })).toEqual(
    [],
  );
  expect(
    mergeChanges(current, { ...current, permissions: ['manage_delivery'] }, base).permissions,
  ).toEqual([]);
});
it('проверяет обязательные поля создания и длину пароля в символах', () => {
  expect(issuesFor(values(), 0).map((i) => i.key)).toEqual(['login', 'display_name', 'password']);
  expect(issuesFor(values(user), 12)).toEqual([]);
  expect(issuesFor(values(user), 11)[0]?.key).toBe('password');
});
