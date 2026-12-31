import { expect, test, vi } from 'vitest';
import { retryAfterMs } from './run';
import { runInterval } from './useRun';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

function failure(status?: number, retryAfter?: string) {
  return Object.assign(new Error(), { status, retryAfter });
}

test('пауза растёт и после временных ошибок, учитывает ограничение сервера', () => {
  expect(runInterval('queued', 1, 6000, null)).toBe(6000);
  expect(runInterval('running', 2, 0, failure())).toBe(4000);
  expect(runInterval('running', 3, 0, failure(408))).toBe(8000);
  expect(runInterval('running', 8, 0, failure(503))).toBe(30000);
  expect(runInterval('running', 9, 0, failure(429, '60'))).toBe(60000);
});

test('без активной карточки и при постоянной ошибке опрос выключен', () => {
  expect(runInterval(undefined, 1, 0, failure())).toBe(false);
  expect(runInterval('succeeded', 2, 0, failure(503))).toBe(false);
  for (const error of [failure(401), failure(403), failure(404), new Error()]) {
    expect(runInterval('running', 2, 0, error)).toBe(false);
  }
});

test('Retry-After принимает только целые секунды и не переполняет таймер', () => {
  expect(retryAfterMs('1.5')).toBe(0);
  expect(retryAfterMs('-1')).toBe(0);
  expect(runInterval('queued', 1, retryAfterMs('2147484'), null)).toBe(false);
  expect(runInterval('running', 2, 0, failure(429, '2147484'))).toBe(false);
});
