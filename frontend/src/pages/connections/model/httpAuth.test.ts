import { expect, it } from 'vitest';
import type { Connection } from '../../../shared/api';
import { httpAuth, httpAuthChanged } from './httpAuth';

const base_url = 'https://service.test:443/api';
const saved: Connection = {
  actions: { view: true, use: true, edit: true, manage: true },
  id: 'source',
  name: 'DemoHTTP',
  source: 'db',
  kind: 'http',
  properties: { base_url, auth: 'bearer' },
  secrets: { token: true },
};
const linked: Connection = {
  ...saved,
  secrets: {},
  http_credential: { linked: true, id: 'common', name: 'Общая' },
};

function submit(values: Record<string, string>, connection?: Connection, test = false) {
  const data = new FormData();
  for (const [key, value] of Object.entries({ base_url, auth: 'bearer', ...values }))
    data.set(key, value);
  return httpAuth(data, connection, test);
}

it('защищает несохранённый ввод и снимает защиту после возврата к исходному способу', () => {
  const fields: Record<string, string> = { auth: 'bearer', http_credential: 'keep' };
  const form = {
    elements: { namedItem: (key: string) => ({ value: fields[key] }) },
  } as HTMLFormElement;
  expect(httpAuthChanged(form, saved)).toBe(false);
  fields.http_credential = 'local';
  expect(httpAuthChanged(form, saved)).toBe(true);
  fields.http_credential = 'keep';
  expect(httpAuthChanged(form, saved)).toBe(false);
  fields.auth = '';
  expect(httpAuthChanged(form, saved)).toBe(true);
});

it('снимает связь и не переносит скрытые реквизиты при смене способа', () => {
  const stale = { token: 'old', auth_header: 'X-Old', user: 'user', password: 'pass' };
  expect(submit({ ...stale, auth: '' }, linked).body).toEqual({
    properties: {},
    http_credential: { action: 'local' },
  });
  expect(submit({ ...stale, auth: 'basic', http_credential: 'local' }, saved).body).toEqual({
    properties: { auth: 'basic', user: 'user' },
    secrets: { password: 'pass' },
    http_credential: { action: 'local' },
  });
  expect(submit({ ...stale, auth: 'header', http_credential: 'local' }).body).toEqual({
    properties: { auth: 'header', auth_header: 'X-Old' },
    secrets: { token: 'old' },
  });
  expect(submit({ auth: 'header' }).error?.path).toBe('auth_header');
});

it('не подставляет прежний секрет в пробу и не переносит его на новый адрес', () => {
  const keep = { http_credential: 'keep' };
  expect(submit(keep, saved).body).toEqual({ properties: { auth: 'bearer' } });
  expect(submit(keep, saved, true).error?.path).toBe('http_credential');
  expect(submit({ ...keep, base_url: 'https://other.test' }, linked).error?.path).toBe(
    'http_credential',
  );
  expect(
    submit({ http_credential: 'use', 'http_credential.id': 'other', token: 'old' }, saved, true)
      .body,
  ).toEqual({ properties: { auth: 'bearer' }, http_credential: { action: 'use', id: 'other' } });
});

it('создаёт общую Basic с явным портом без локального пользователя', () => {
  const create = {
    auth: 'basic',
    http_credential: 'create',
    'http_credential.name': 'Team',
    user: 'root',
    password: 'x:y',
  };
  expect(submit(create).body).toEqual({
    properties: { auth: 'basic' },
    http_credential: {
      action: 'create',
      name: 'Team',
      host: 'service.test:443',
      value: 'root:x:y',
    },
  });
  expect(submit({ ...create, user: 'bad:user' }).error?.path).toBe('user');
  expect(submit({ ...create, password: '' }).error?.path).toBe('password');
});

it('требует текущую связь, ревизию и подтверждение общей замены', () => {
  const replace = {
    http_credential: 'replace',
    token: 'fresh',
    'http_credential.etag': '"v4"',
    'http_credential.id': 'common',
    'http_credential.host': 'service.test',
    'http_credential.confirm_all': 'on',
  };
  expect(submit(replace, linked).body?.http_credential).toEqual({
    action: 'replace',
    id: 'common',
    etag: '"v4"',
    host: 'service.test',
    value: 'fresh',
    confirm_all: true,
  });
  for (const field of ['etag', 'id', 'confirm_all']) {
    expect(submit({ ...replace, ['http_credential.' + field]: '' }, linked).error).toBeDefined();
  }
  expect(submit(replace, saved).error).toBeDefined();
});
