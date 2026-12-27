import { expect, test, vi } from 'vitest';
import { historyPeriod } from './period';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://prism.test/')));

test('День перехода на летнее и зимнее время определяется по локальной дате', () => {
  const timezone = 'Europe/Berlin';
  expect(
    historyPeriod({ timezone, from: '2026-03-28T23:00:00Z', to: '2026-03-29T22:00:00Z' }),
  ).toContain('29 марта 2026');
  expect(
    historyPeriod({ timezone, from: '2026-10-24T22:00:00Z', to: '2026-10-25T23:00:00Z' }),
  ).toContain('25 октября 2026');
  expect(
    historyPeriod({ timezone, from: '2026-10-25T00:30:00Z', to: '2026-10-25T01:30:00Z' }),
  ).toContain('02:30:00 UTC+02:00, 25.10.2026 02:30:00 UTC+01:00');
});
