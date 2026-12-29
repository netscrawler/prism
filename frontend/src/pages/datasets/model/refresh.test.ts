import { expect, it, vi } from 'vitest';
import { refreshIssue, replaceRows, rowsText, patch } from './refresh';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('сохраняет точные числа и незавершённый ввод строк в черновике', () => {
  const path = ['materialization', 'combinations'];
  const original =
    '{"nodes":[],"outputs":[],"x-ui":{"n":9007199254740993},"materialization":{"combinations":[{}]}}';
  const incomplete = replaceRows(original, path, '[{"id":');
  expect(rowsText(incomplete, path)).toBe('[{"id":');
  expect(refreshIssue(incomplete)).toContain('JSON');
  const rows = '[{"id":9007199254740995}]';
  const text = patch(replaceRows(incomplete, path, rows), [
    ['materialization', 'cron'],
    '0 0 * * *',
  ]);
  expect(rowsText(text, path)).toBe(rows);
  expect(text).toContain('9007199254740993');
  expect(refreshIssue(text)).toBe('');
  expect(refreshIssue(replaceRows(text, path, '[{"id":1,"id":2}]'))).toContain('JSON');
});
it('ограничивает возраст последнего успеха и историю', () => {
  const cache = { ttl_seconds: 30, on_error: 'last_success', max_age_seconds: 30 };
  expect(refreshIssue(JSON.stringify({ cache }))).toContain('TTL');
  cache.max_age_seconds++;
  expect(refreshIssue(JSON.stringify({ cache }))).toBe('');
  for (const n of [0, -1, 1.1, 2147483648])
    expect(refreshIssue(JSON.stringify({ cache, retention: { max_versions: n } }))).toBeTruthy();
});
