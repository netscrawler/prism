import { expect, it } from 'vitest';
import { secretErrors } from './form';

const valid = { name: 'метрики', host: 'пример.рф:443', value: ' ' };

it('считает байты UTF-8 без удаления пробелов', () => {
  expect(secretErrors(valid)).toEqual({});
  const value = 'Я'.repeat(32768);
  expect(secretErrors({ ...valid, value })).toEqual({});
  for (const input of ['', value + ' '])
    expect(secretErrors({ ...valid, value: input }).value).toBeTruthy();
});

it('проверяет неизменяемое имя только при создании', () => {
  const name = '🗝'.repeat(128);
  expect(secretErrors({ ...valid, name })).toEqual({});
  expect(secretErrors({ host: valid.host, value: valid.value })).toEqual({});
  for (const input of ['', name + 'a', ' abc', 'abc ', 'a\tb'])
    expect(secretErrors({ ...valid, name: input }).name).toBeTruthy();
});

it('допускает имя хоста или IPv6 с необязательным портом', () => {
  for (const host of [
    'Billing.Local:8080',
    'localhost',
    '127.0.0.1:8000',
    '[2001:DB8::1]',
    '::1',
    '[::1]:8000',
  ])
    expect(secretErrors({ ...valid, host }), host).toEqual({});
  for (const host of [
    '',
    '.',
    'https://a',
    'a/b',
    'a\\b',
    'user@a',
    'a?q',
    'a#id',
    'bad host',
    'a:',
    'a:0',
    'a:65536',
    'a:https',
    '[a]:443',
    'a::zzz',
  ])
    expect(secretErrors({ ...valid, host }).host, host).toBeTruthy();
});
