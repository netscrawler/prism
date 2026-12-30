import { expect, test } from 'vitest';
import { exclusiveEnd, periodError } from './CreatedPeriod';

test('конец дня переносится на следующие сутки только без ручного времени', () => {
  expect(exclusiveEnd('')).toBe('');
  expect(exclusiveEnd('2028-02-29')).toBe('2028-03-01T00:00');
  expect(exclusiveEnd('2026-12-31')).toBe('2027-01-01T00:00');
  expect(exclusiveEnd('2026-12-31T00:00')).toBe('2026-12-31T00:00');
  expect(periodError('2026-12-31T00:00', '2026-12-31')).toBeUndefined();
  expect(periodError('2026-12-31T00:00', '2026-12-31T00:00')).toContain('позже');
});

test('незавершённое и неверное время не применяется даже с одной границей', () => {
  for (const time of ['', '1', '24:00', '09:60', '00:00:01']) {
    expect(periodError('2026-12-31T' + time, '')).toBeTruthy();
  }
  expect(periodError('', '2026-12-31T23:59:6', true)).toBeTruthy();
  expect(periodError('', '2026-12-31T23:59:06', true)).toBeUndefined();
});
