import { QueryClient } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { logout, setCsrfProvider, type Me } from '../../../shared/api';
import { createSession } from './Session';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const network = vi.fn<(request: Request) => Promise<Response>>();
const editor: Me = {
  id: 'editor',
  login: 'editor',
  display_name: '',
  email: '',
  source: 'local',
  role: 'editor',
  permissions: ['manage_delivery'],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'editor-csrf',
  report_timezone: 'Europe/Moscow',
};

beforeEach(() => vi.stubGlobal('fetch', network.mockReset()));
afterEach(() => setCsrfProvider(() => null));

it('проверяет me до открытия закрытого экрана и различает гостя и обязательную смену', async () => {
  const session = createSession(new QueryClient());
  const restricted = { ...editor, must_change_password: true };
  network.mockResolvedValueOnce(Response.json({ error: 'unauthorized' }, { status: 401 }));
  network.mockResolvedValueOnce(Response.json(restricted));
  network.mockResolvedValueOnce(Response.json(editor));

  expect(session.getState()).toEqual({ status: 'checking' });
  const check = session.check();
  expect(session.getState()).toEqual({ status: 'checking' });
  await check;
  expect(network.mock.calls[0]?.[0].url).toBe('https://cabinet.test/api/v1/auth/me');
  expect(session.getState()).toEqual({ status: 'guest' });

  await session.check();
  expect(session.getState()).toEqual({ status: 'restricted', me: restricted });
  await session.check();
  expect(session.getState()).toEqual({ status: 'authenticated', me: editor });
});

it('скрывает профиль и CSRF при обрыве связи до явной повторной проверки', async () => {
  const session = createSession(new QueryClient());
  session.replace(editor);
  network.mockRejectedValueOnce(new TypeError('offline'));
  network.mockResolvedValueOnce(Response.json(editor));

  await session.check();
  expect(session.getState().status).toBe('unavailable');
  expect(session.readCsrf()).toBeNull();
  expect(network).toHaveBeenCalledTimes(1);

  await session.check();
  expect(session.getState().status).toBe('authenticated');
  expect(session.readCsrf()).toBe(editor.csrf_token);
});

it.each([200, 500])(
  'применяет следующий CSRF к SDK и отклоняет запоздалый ответ проверки %d',
  async (status) => {
    const queries = new QueryClient();
    const session = createSession(queries);
    setCsrfProvider(session.readCsrf);
    const next = { ...editor, id: 'next', csrf_token: 'next-csrf', permissions: [] };
    let release!: () => void;
    const delayed = new Promise<Response>((resolve) => {
      release = () =>
        resolve(Response.json(status === 200 ? editor : { error: 'internal' }, { status }));
    });
    network.mockReturnValueOnce(delayed);
    network.mockResolvedValueOnce(new Response(null, { status: 204 }));

    session.replace(editor);
    queries.setQueryData(['profile', 'sessions'], [{ id: 'old-session' }]);
    const check = session.check();
    await vi.waitFor(() => expect(network).toHaveBeenCalledTimes(1));
    expect(session.readCsrf()).toBeNull();
    session.replace(next);
    release();
    await check;

    expect(queries.getQueryData(['profile', 'sessions'])).toBeUndefined();
    expect(session.getState()).toEqual({ status: 'authenticated', me: next });
    await logout();
    expect(network.mock.calls[1]?.[0].headers.get('X-CSRF-Token')).toBe('next-csrf');
  },
);

it('сохраняет кеш при тех же правах и очищает при их снижении', async () => {
  const queries = new QueryClient();
  const session = createSession(queries);
  const profileKey = ['profile', 'sessions'];
  const viewer: Me = { ...editor, permissions: [], role: 'viewer' };
  session.replace(editor);
  queries.setQueryData(profileKey, [{ id: 'editor-session' }]);
  network.mockResolvedValueOnce(Response.json(editor));
  network.mockResolvedValueOnce(Response.json(viewer));

  await session.check();
  expect(queries.getQueryData(profileKey)).toEqual([{ id: 'editor-session' }]);
  await session.check();
  expect(queries.getQueryData(profileKey)).toBeUndefined();
  expect(session.getState()).toEqual({ status: 'authenticated', me: viewer });
});

it('обновляет Telegram без скрытия профиля, но изолирует новую учётку', async () => {
  const queries = new QueryClient();
  const session = createSession(queries);
  session.replace(editor);
  const version = session.getVersion();
  const linked = { ...editor, telegram_linked: true };
  network.mockResolvedValueOnce(Response.json(linked));
  const refresh = session.refreshProfile();
  expect(session.getState().status).toBe('authenticated');
  expect((await refresh).ok).toBe(true);
  expect(session.getState()).toEqual({ status: 'authenticated', me: linked });
  expect(session.getVersion()).toBe(version);

  queries.setQueryData(['profile'], ['private']);
  network.mockResolvedValueOnce(Response.json({ ...editor, id: 'other' }));
  expect((await session.refreshProfile()).ok).toBe(false);
  expect(session.getVersion()).toBeGreaterThan(version);
  expect(queries.getQueryData(['profile'])).toBeUndefined();

  network.mockResolvedValueOnce(Response.json(linked));
  const pending = session.refreshProfile();
  session.replace(null);
  expect((await pending).ok).toBe(false);
  expect(session.getState().status).toBe('guest');
});

it('отличает смену описания от замены группы с тем же именем', async () => {
  const session = createSession(new QueryClient());
  const profile = (id: string, description: string) => ({
    ...editor,
    groups: ['Отдел'],
    group_details: [{ id, name: 'Отдел', description }],
  });
  const first = '00000000-0000-0000-0000-000000000001';
  session.replace(profile(first, ''));
  const version = session.getVersion();
  network.mockResolvedValueOnce(Response.json(profile(first, 'Сводки')));
  await session.check();
  expect(session.getVersion()).toBe(version);
  network.mockResolvedValueOnce(
    Response.json(profile('00000000-0000-0000-0000-000000000002', 'Сводки')),
  );
  await session.check();
  expect(session.getVersion()).toBeGreaterThan(version);
});

it('сохраняет форму при добавлении и исключении самого admin, но сбрасывает при другой смене доступа', async () => {
  const session = createSession(new QueryClient());
  const admin: Me = { ...editor, role: 'admin', group_details: [] };
  session.replace(admin);
  const version = session.getVersion();
  const updated = {
    ...admin,
    groups: ['Север'],
    group_details: [{ id: 'north', name: 'Север', description: '' }],
  };
  network.mockResolvedValueOnce(Response.json(updated));
  expect((await session.refreshProfile(undefined, { name: 'Север' })).ok).toBe(true);
  expect(session.getVersion()).toBe(version);
  expect(session.getState()).toEqual({ status: 'authenticated', me: updated });
  network.mockResolvedValueOnce(Response.json(admin));
  expect((await session.refreshProfile(undefined, 'north')).ok).toBe(true);
  expect(session.getVersion()).toBe(version);
  expect(session.getState()).toEqual({ status: 'authenticated', me: admin });
  network.mockResolvedValueOnce(Response.json({ ...updated, role: 'viewer' }));
  expect((await session.refreshProfile(undefined, 'north')).ok).toBe(false);
  expect(session.getVersion()).toBeGreaterThan(version);
});

it('при сверке созданной группы сбрасывает форму, если изменились и другие членства', async () => {
  const session = createSession(new QueryClient());
  const admin: Me = { ...editor, role: 'admin', group_details: [] };
  session.replace(admin);
  const version = session.getVersion();
  const next = {
    ...admin,
    groups: ['Север', 'Юг'],
    group_details: [
      { id: 'north', name: 'Север', description: '' },
      { id: 'south', name: 'Юг', description: '' },
    ],
  };
  network.mockResolvedValueOnce(Response.json(next));
  expect((await session.refreshProfile(undefined, { name: 'Север' })).ok).toBe(false);
  expect(session.getVersion()).toBeGreaterThan(version);
});

it('отказ Telegram снимает привязку до новой проверки профиля', async () => {
  const session = createSession(new QueryClient());
  const linked = {
    ...editor,
    telegram_linked: true,
    personal_delivery: { email: null, telegram: 'v1' },
  };
  session.replace(linked);
  session.telegramUnlinked();
  expect(session.getState()).toEqual({ status: 'authenticated', me: editor });
  network.mockResolvedValueOnce(Response.json(linked));
  await session.refreshProfile();
  expect(session.getState()).toEqual({ status: 'authenticated', me: linked });
});

it('отличает подтверждённую потерю сеанса от сбоя, первого визита и выхода', async () => {
  const session = createSession(new QueryClient());
  session.replace(editor);
  network.mockRejectedValueOnce(new Error('offline'));
  await session.check();
  expect(session.getState().status).toBe('unavailable');
  for (const preserveGuest of [false, true]) {
    network.mockResolvedValueOnce(new Response(null, { status: 401 }));
    await session.check({ preserveGuest });
    expect(session.getState()).toEqual({ status: 'guest', ended: true });
  }
  session.replace(editor);
  session.replace(null);
  expect(session.getState()).toEqual({ status: 'guest' });
});

it('сразу сообщает соседним вкладкам о повторном входе даже при сбое проверки', async () => {
  const notify = vi.fn();
  const session = createSession(new QueryClient(), notify);
  network.mockResolvedValueOnce(new Response(null, { status: 503 }));
  const pending = session.recheckAfterLogin();
  expect(notify).toHaveBeenCalledTimes(1);
  expect(await pending).toBe('unavailable');
  expect(session.readCsrf()).toBeNull();
});

it('отличает потерю сеанса в соседней вкладке от явного выхода', async () => {
  const notify = vi.fn();
  const session = createSession(new QueryClient(), notify);
  session.replace(editor);
  notify.mockClear();
  network.mockResolvedValueOnce(new Response(null, { status: 401 }));
  await session.refreshProfile();
  expect(notify).toHaveBeenLastCalledWith(undefined);
  expect(session.getState()).toEqual({ status: 'guest', ended: true });
  for (const event of ['changed', 'ended'] as const) {
    session.replace(editor);
    network.mockResolvedValueOnce(new Response(null, { status: 401 }));
    await session.foreignChange(event);
    expect(session.getState()).toEqual(
      event === 'changed' ? { status: 'guest', ended: true } : { status: 'guest' },
    );
  }
});
