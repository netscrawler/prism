import { expect, it } from 'vitest';
import { displayedPeriod, initialPeriod, resolvePeriod } from './period';

const range = (from: string, to: string, zone = 'Europe/Berlin') =>
  resolvePeriod({ ...initialPeriod('custom'), from, to }, zone);

it.each(['today', 'yesterday', 'week', 'month'])('передаёт только пресет %s', (preset) => {
  expect(resolvePeriod(initialPeriod(preset), 'UTC').period).toEqual({ preset });
});

it.each([
  ['03-29', '03-30', '+01:00', '+02:00', 23],
  ['10-25', '10-26', '+02:00', '+01:00', 25],
] as const)('учитывает смену смещения %s', (start, end, a, b, hours) => {
  const from = '2026-' + start + 'T00:00',
    to = '2026-' + end + 'T00:00';
  const result = range(from, to);
  expect(result.period).toEqual({ from: from + ':00' + a, to: to + ':00' + b });
  expect(result.minutes).toBe(hours * 60);
});

it('требует исправления пропущенного часа и выбора обоих смещений при повторе', () => {
  expect(range('2026-03-29T02:30', '2026-03-29T03:30').error).toMatch(/не существует/);
  const draft = { ...initialPeriod('custom'), from: '2026-10-25T02:30', to: '2026-10-25T02:30' };
  expect(resolvePeriod(draft, 'Europe/Berlin').error).toMatch(/смещение/);
  expect(
    resolvePeriod({ ...draft, fromOffset: '+02:00', toOffset: '+01:00' }, 'Europe/Berlin').minutes,
  ).toBe(60);
  expect(range('2026-04-05T01:45', '2026-04-05T02:30', 'Australia/Lord_Howe').fromOffsets).toEqual([
    '+11:00',
    '+10:30',
  ]);
});

it('проверяет обе границы и фактическую длительность до 366 суток включительно', () => {
  const from = '2024-01-01T00:00';
  expect(range(from, '2025-01-01T00:00').minutes).toBe(366 * 1440);
  for (const to of ['', from, '2023-12-31T23:59', '2025-01-01T00:01']) {
    const result = range(from, to);
    expect(result.period).toBeUndefined();
    expect(result.error).toBeTruthy();
  }
});

it('сохраняет точные границы снимка при переводе в часовой пояс отчётов', () => {
  const zone = 'Europe/Berlin';
  const period = { from: '2026-10-25T00:15:01.123456789Z', to: '2026-10-25T01:15:30Z' };
  const saved = { ...period, preset: 'today' as const };
  const draft = displayedPeriod(saved, zone);
  expect(draft).toMatchObject({
    from: '2026-10-25T02:15',
    to: '2026-10-25T02:15',
    fromOffset: '+02:00',
    toOffset: '+01:00',
  });
  expect(resolvePeriod(draft, zone).period).toEqual(period);
});

it('не округляет интервал короче миллисекунды до нуля', () => {
  const period = { from: '2026-10-25T00:15:01.123456788Z', to: '2026-10-25T00:15:01.123456789Z' };
  expect(resolvePeriod(displayedPeriod(period, 'UTC'), 'UTC').period).toEqual(period);
});
