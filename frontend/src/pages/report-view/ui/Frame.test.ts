import { expect, test } from 'vitest';
import { versionPath } from './Frame';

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
