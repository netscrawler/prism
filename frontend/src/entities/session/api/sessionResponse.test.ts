import { beforeEach, expect, it, vi } from 'vitest';
import type { Me } from '../../../shared/api';
import { readSession } from './readSession';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const fetch = vi.fn<(request: Request) => Promise<Response>>();
const account: Me = {
  id: '00000000-0000-0000-0000-000000000001',
  login: 'viewer',
  display_name: '',
  email: '',
  source: 'local',
  role: 'viewer',
  permissions: [],
  groups: [],
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'test-csrf',
  must_change_password: false,
  report_timezone: 'Europe/Moscow',
};

beforeEach(() => vi.stubGlobal('fetch', fetch.mockReset()));

it.each([
  account,
  {
    ...account,
    source: 'ldap',
    role: 'editor',
    permissions: ['publish_reports'],
    groups: ['reports'],
  },
  { ...account, role: 'admin', must_change_password: true },
])('принимает профиль с корректными полями браузерной сессии ($role)', async (body) => {
  fetch.mockResolvedValueOnce(Response.json(body));
  await expect(readSession(new AbortController().signal)).resolves.toEqual(body);
});

it('пустой успешный ответ требует перепроверки сессии', async () => {
  fetch.mockResolvedValueOnce(
    new Response(null, {
      headers: { 'Content-Type': 'application/json', 'Content-Length': '0' },
    }),
  );
  await expect(readSession(new AbortController().signal)).rejects.toThrow(
    'Проверка сессии не завершилась',
  );
  expect(fetch).toHaveBeenCalledTimes(1);
});

it.each([
  { id: null },
  { login: undefined },
  { display_name: null },
  { email: [] },
  { source: null },
  { role: 'owner' },
  { permissions: null },
  { permissions: ['unknown'] },
  { groups: undefined },
  { groups: [1] },
  { group_details: null },
  { group_details: [null], groups: ['A'] },
  { group_details: [{ id: account.id, name: 'A', description: 1 }], groups: ['A'] },
  { group_details: [{ id: account.id, name: 'A', description: '' }], groups: ['B'] },
  { telegram_linked: 0 },
  { personal_delivery: undefined },
  { personal_delivery: { email: 1, telegram: null } },
  { personal_delivery: { email: null, telegram: '' } },
  { csrf_token: null },
  { csrf_token: '' },
  { must_change_password: 'false' },
  { report_timezone: '' },
])('отклоняет профиль с полем %j неверного формата', async (invalid) => {
  fetch.mockResolvedValueOnce(Response.json({ ...account, ...invalid }));
  await expect(readSession(new AbortController().signal)).rejects.toThrow(
    'Проверка сессии не завершилась',
  );
});

it('распознаёт 401 как отсутствие сессии', async () => {
  fetch.mockResolvedValueOnce(new Response(null, { status: 401 }));
  await expect(readSession(new AbortController().signal)).resolves.toBeNull();
});
