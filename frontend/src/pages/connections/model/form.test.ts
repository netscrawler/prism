import { expect, it } from 'vitest';
import type { ConnectionFieldSchema } from '../../../shared/api';
import { connectionFields, connectionInput } from './form';

const string = { type: 'string' } as const;
const secret = { ...string, 'x-secret': true } as const;
const schema: ConnectionFieldSchema = {
  type: 'object',
  properties: {
    url: string,
    basic_auth: { type: 'object', properties: { user: string, password: secret } },
    bearer_token: secret,
    grafana: string,
    datasource_uid: string,
    timeout: { type: 'integer' },
  },
};
const fields = connectionFields(schema, { basic_auth: null })!;
const saved = { 'basic_auth.password': true };
function submit(values: Record<string, string>, test = false) {
  const data = new FormData();
  for (const [key, value] of Object.entries(values)) data.set(key, value);
  return connectionInput('prometheus', 'source', fields, data, saved, test);
}
it('сохраняет регистр и вложенность открытых полей, разделяет замену и очистку', () => {
  const data = { url: 'https://example.test', 'basic_auth.user': 'user', timeout: '12' };
  expect(submit(data).body).toEqual({
    kind: 'prometheus',
    name: 'source',
    properties: { url: data.url, basic_auth: { user: 'user' }, timeout: 12000000000 },
    secrets: {},
  });
  expect(
    submit({ ...data, 'action.basic_auth.password': 'replace', 'basic_auth.password': 'value' })
      .body?.secrets,
  ).toEqual({ 'basic_auth.password': 'value' });
  expect(submit({ ...data, 'action.basic_auth.password': 'clear' }).body?.secrets).toEqual({
    'basic_auth.password': null,
  });
  expect(submit(data, true).error?.path).toBe('basic_auth.password');
  expect(submit({ ...data, 'action.basic_auth.password': 'replace' }).error?.path).toBe(
    'basic_auth.password',
  );
});
it('различает прямой URL, Grafana и конфликтующие учётные данные', () => {
  const proxy = { grafana: 'proxy', datasource_uid: 'uid' };
  expect(submit(proxy).body?.properties).toEqual(proxy);
  expect(submit({ grafana: 'proxy' }).error?.path).toBe('datasource_uid');
  expect(submit({ ...proxy, url: 'https://example.test' }).error).toBeDefined();
  expect(
    submit({ ...proxy, 'action.bearer_token': 'replace', bearer_token: 'token' }).error,
  ).toBeDefined();
});
it('блокирует несовместимую схему и потерю точности', () => {
  expect(connectionFields(schema, { other: 'unknown' })).toBeUndefined();
  expect(connectionFields(schema, { basic_auth: { password: 'unsafe' } })).toBeUndefined();
  expect(connectionFields(schema, { timeout: Number.MAX_SAFE_INTEGER + 1 })).toBeUndefined();
  expect(
    connectionFields(
      { ...schema, properties: { bearer_token: string } },
      {},
      { bearer_token: true },
    ),
  ).toBeUndefined();
});
it('сохраняет HTTP-заголовки и отклоняет дубликаты без учёта регистра', () => {
  const fields = connectionFields(
    {
      type: 'object',
      properties: { base_url: string, headers: { type: 'object', additionalProperties: string } },
    },
    { headers: null },
  )!;
  const data = new FormData();
  data.set('base_url', 'https://example.test');
  data.append('headerName', 'X-Trace');
  data.append('headerValue', 'yes');
  const read = () => connectionInput('http', 'source', fields, data, undefined, false);
  expect(read().body?.properties.headers).toEqual({ 'X-Trace': 'yes' });
  data.append('headerName', 'x-trace');
  data.append('headerValue', 'no');
  expect(read().error).toMatchObject({ path: 'headers', headerIndex: 1 });
});
it('различает необязательный boolean и false, не разрешает очищать DSN', () => {
  const fields = connectionFields(
    {
      type: 'object',
      required: ['dsn'],
      properties: { read_only: { type: 'boolean' }, dsn: secret },
    },
    { read_only: null },
  )!;
  const data = new FormData();
  const read = () => connectionInput('postgres', 'source', fields, data, { dsn: true }, false);
  expect(read().body?.properties).toEqual({});
  data.set('read_only', 'false');
  expect(read().body?.properties).toEqual({ read_only: false });
  data.set('action.dsn', 'clear');
  expect(read().error?.path).toBe('dsn');
});

it('не отправляет учётные данные через открытый URL', () => {
  expect(submit({ url: 'https://user:password@example.test' }).error?.path).toBe('url');
  expect(submit({ url: 'example.test' }).error?.path).toBe('url');
});

it('@B02 №082 переводит секунды без округления до наносекунд', () => {
  const url = 'https://example.test';
  for (const [timeout, expected] of [
    ['30', 30000000000],
    ['0.000000001', 1],
    ['0', 0],
    ['0.123456789', 123456789],
    ['9007199.254740991', Number.MAX_SAFE_INTEGER],
  ] as const) {
    expect(submit({ url, timeout }).body?.properties.timeout).toBe(expected);
    expect(
      connectionFields(schema, { timeout: expected })?.find((f) => f.path === 'timeout')?.value,
    ).toBe(timeout);
  }
  for (const timeout of ['-1', '1.0000000001', '9007199.254740992'])
    expect(submit({ url, timeout }).error?.path).toBe('timeout');
});
