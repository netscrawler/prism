import { expect, it } from 'vitest';
import type { Me } from '../../../shared/api';
import { can, type Action } from './permissions';

const editor: Me = {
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

const personal: Action[] = ['profile', 'password', 'reports', 'own_runs'];
const editing: Action[] = [
  'edit_reports',
  'report_access',
  'full_journal',
  'read_resources',
  'read_delivery',
];
const administration: Action[] = ['restore_reports', 'delete_reports', 'administration'];
const flags: Me['permissions'] = ['publish_reports', 'manage_delivery'];
const all = [...personal, ...editing, ...administration, ...flags];

it('не даёт зрителю права редактора даже при лишних флагах', () => {
  expect(
    all.filter((action) => can({ ...editor, role: 'viewer', permissions: flags }, action)),
  ).toEqual(personal);
});

const combinations: Me['permissions'][] = [[], ['publish_reports'], ['manage_delivery'], flags];
for (const permissions of combinations) {
  it(`независимо проверяет флаги редактора [${permissions}]`, () => {
    expect(all.filter((action) => can({ ...editor, permissions }, action))).toEqual([
      ...personal,
      ...editing,
      ...permissions,
    ]);
  });
}

it('администратору доступны оба флага и страница пароля независимо от источника', () => {
  const admin = { ...editor, role: 'admin' } as const;
  expect(all.filter((action) => can(admin, action))).toEqual(all);
  expect(can({ ...admin, source: 'ldap' }, 'password')).toBe(true);
  expect(all.filter((action) => can({ ...admin, must_change_password: true }, action))).toEqual([
    'password',
  ]);
});
