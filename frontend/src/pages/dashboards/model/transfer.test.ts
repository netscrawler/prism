import { expect, it, vi } from 'vitest';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
import { exportTransfer, parseTransfer } from './transfer';

it('переносит конфигурацию и снимок панели без локальных привязок, прав и результатов', () => {
  const raw = `{"name":"Заказы","description":"День","level":"manage","password":"private",
    "links":["private"],"result":"private","definition":{"schema_version":2,
    "nodes":[{"id":"a","connection":"orders","properties":{"limit":9007199254740993}}],
    "variables":[{"id":"city","type":"text","column":"city","scope":"dashboard"}],
    "panels":[{"id":"p","library":{"id":"private","version":1},"title":"Итог",
      "nodes":[{"id":"b","properties":{"rate":0.1234567890123456789}}]}]}}`;
  const file = exportTransfer(raw);
  expect(file).not.toContain('private');
  expect(file).toContain('9007199254740993');
  expect(file).toContain('0.1234567890123456789');
  const doc = parseTransfer(file);
  const { name, description, definition } = JSON.parse(raw);
  delete definition.panels[0].library;
  expect(doc).toEqual({ name, description, definition });
});

it('не скачивает явные учётные данные из локального графа', () => {
  for (const properties of [
    { options: { headers: { Authorization: 'private' } } },
    { options: { headers: { 'X-Local': 'private' }, auth_header: 'x-local' } },
    { params: { api_key: 'private' } },
    { params: { key: 'private' } },
    { params: { clientSecret: 'private' } },
    { card_uuid: 'https://example.test/?accessToken=private' },
    { card_uuid: 'https://example.test/?access_token=private' },
    { card_uuid: 'https://example.test/shared/dashboards/private' },
  ]) {
    const raw = JSON.stringify({
      name: 'Данные',
      definition: {
        schema_version: 2,
        panels: [{ id: 'p', nodes: [{ id: 'http', component: 'src.http', properties }] }],
      },
    });
    expect(() => exportTransfer(raw)).toThrow(/учётные данные/);
  }
});

it('отклоняет чужой формат, неоднозначный JSON и внешние права', () => {
  for (const raw of [
    '{',
    'null',
    '{"name":"a","name":"b","definition":{"schema_version":2,"panels":[]}}',
    '{"name":"a","definition":{"schema_version":1,"panels":[]}}',
    '{"name":"a","access":[],"definition":{"schema_version":2,"panels":[]}}',
  ])
    expect(() => parseTransfer(raw)).toThrow();
});

it('сохраняет ссылку на секрет HTTP, не запрашивая его значение', () => {
  const raw =
    '{"name":"Данные","definition":{"schema_version":2,"nodes":[{"component":"src.http","connection":"web","properties":{"secret":"billing"}}],"panels":[]}}';
  expect(exportTransfer(raw)).toBe(raw);
});
