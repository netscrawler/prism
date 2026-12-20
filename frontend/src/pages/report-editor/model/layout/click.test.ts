import { expect, it } from 'vitest';
import { fieldIssue, validAddress } from './click';

it('проверяет объявленные колонки как сервер, разрешая integer для number', () => {
  const types = new Map([
    ['sum', 'integer'],
    ['rate', 'number'],
  ]);
  expect(fieldIssue(types, 'sum', 'integer')).toBeUndefined();
  expect(fieldIssue(types, 'sum', 'number')).toBeUndefined();
  expect(fieldIssue(types, 'rate', 'integer')).toMatch(/number.*integer/);
  expect(fieldIssue(types, 'lost', 'string')).toContain('lost');
  expect(fieldIssue(undefined, 'dynamic', 'date')).toBeUndefined();
  expect(fieldIssue(new Map(), 'dynamic', 'date')).toBeUndefined();
});
it('ограничивает адрес ссылки HTTP(S) и оставляет подстановки для проверки сервером', () => {
  for (const bad of [
    'javascript:run()',
    '//example.org',
    'https:///path',
    'http://?q',
    'https://bad:port',
  ])
    expect(validAddress(bad)).toBe(false);
  expect(validAddress('HTTPS://example.org/?q=${row["order id"]}')).toBe(true);
});
