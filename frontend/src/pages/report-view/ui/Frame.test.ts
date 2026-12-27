import { expect, test, vi } from 'vitest';
import { resultPath, versionPath } from './Frame';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://prism.test/')));
const origin = 'https://prism.test';
const path = '/api/v1/reports/1/dashboards/sales/versions/2';

test('принимается только точный URL выбранной версии', () => {
  expect(versionPath(origin + path, origin, '1', 'sales', '2')).toBe(path);
  for (const url of [
    'https://other.test' + path,
    origin + path.replace('/1/', '/3/'),
    origin + path.replace('/sales/', '/orders/'),
    origin + path.replace('/versions/', '/live/'),
    origin + path + '3',
    origin + path + '?redirect=1',
  ])
    expect(() => versionPath(url, origin, '1', 'sales', '2')).toThrow();
});

test('проверяет живой результат и допускает версию только при ожидании', () => {
  const uuid = '11111111-2222-4333-8444-555555555555';
  const live = path.replace('versions/2', 'live/' + uuid);
  const version = path.replace('versions/2', 'versions/' + uuid);
  const parse = (url: string, pending = false) =>
    resultPath(url, origin, '1', 'sales', pending ? 'pending' : 'live');
  expect(parse(live)).toEqual({ src: live, kind: 'live', resultId: uuid });
  expect(parse(origin + live, true).src).toBe(live);
  expect(parse(version, true).kind).toBe('versions');
  for (const bad of [
    version,
    path,
    live + '?',
    live + '#',
    live + '/',
    live.replace('live', 'invalid'),
    live.replace('/1/', '/3/'),
    live.replace('sales', 'other'),
    'https://other.test' + live,
    '/x/..' + live,
    live.slice(0, -1),
  ])
    expect(() => parse(bad)).toThrow();
});

test('однократный просмотр принимает свой HTML или точную историю, без подмены живым URL', () => {
  const id = '11111111-2222-4333-8444-555555555555';
  const src = '/api/v1/reports/1/outputs/sales/view/' + id;
  const parse = (url: string) => resultPath(url, origin, '1', 'sales', 'output');
  expect(parse(src)).toEqual({ kind: 'view', src, resultId: id });
  expect(parse(path.replace('versions/2', 'versions/' + id)).kind).toBe('versions');
  expect(() => resultPath(src, origin, '1', 'sales', 'live')).toThrow();
  for (const bad of [
    src + '?',
    src.replace('sales', 'other'),
    src.replace('outputs', 'dashboards').replace('view', 'live'),
    'https://other.test' + src,
  ])
    expect(() => parse(bad)).toThrow();
});
