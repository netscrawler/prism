import { expect, it } from 'vitest';
import { cronExpression, issuesFor, scheduleFor, values } from './form';

it.each([
  ['0 0 * * *', '00:00', '*'],
  ['30 9 * * 1-5', '09:30', '1-5'],
  ['59 23 * * 0,3', '23:59', ['0', '3']],
  ['1 8 * * 0', '08:01', ['0']],
] as const)('восстанавливает время и дни из %s', (cron, time, days) => {
  const schedule = scheduleFor(cron);
  expect(schedule).toEqual({ time, days });
  expect(cronExpression(schedule!)).toBe(cron);
});

it.each(['*/15 8-18 * * 1-5', '*/5 * * * *', '0 9 1,15 * *', '0 8 31 2 1', '0 9 1 1,3,12 *'])(
  'восстанавливает все пять полей %s',
  (cron) => {
    expect(cronExpression(scheduleFor(cron)!)).toBe(cron);
  },
);

it('при смене минут сохраняет имена дней и месяцев, пробелы и формат часа', () => {
  const cron = '0  08 * JAN,APR MON-FRI';
  expect(cronExpression({ ...scheduleFor(cron)!, time: '08:15' }, cron)).toBe(
    '15  08 * JAN,APR MON-FRI',
  );
});

it('распознаёт имена дней и месяцев', () => {
  expect(scheduleFor('0 8 * JAN,APR MON,FRI')).toEqual({
    time: '08:00',
    days: ['1', '5'],
    months: ['1', '4'],
  });
});

it.each([
  '5/15 8-18 * * *',
  '*/0 8-18 * * *',
  '*/10 18-8 * * *',
  '*/10 1-24 * * *',
  '0 9 32 * *',
  '0 9 1 0 *',
  '5-50/5 8-18 * * 1-5',
  '0 9 * MON *',
  '0 9 * *',
  '60 9 * * *',
  '0 24 * * *',
  '0 9 * * 7',
  '0 9 * * 1,',
])('оставляет %s для ручного ввода', (cron) => expect(scheduleFor(cron)).toBeUndefined());

it('не подставляет время или дни, пока выбор не закончен', () => {
  expect(cronExpression({ time: '', days: '*' })).toBe('');
  expect(cronExpression({ time: '09:00', days: '*', dates: [] })).toBe('');
  expect(cronExpression({ time: '09:00', days: '*', months: [] })).toBe('');
  expect(cronExpression({ time: '', days: '*', interval: { step: '15', from: '8', to: '' } })).toBe(
    '',
  );
  expect(cronExpression({ time: '09:00', days: [] })).toBe('');
  expect(cronExpression({ time: '09:00', days: '' })).toBe('');
});

const input = {
  name: 'Утро',
  description: null,
  enabled: true,
  cron: '0 8 * * MON-FRI',
} as const;

it('при отключении сохраняет только поля расписания', () => {
  const form = values({
    ...input,
    id: '1',
    revision: 2,
    actions: { view: true, edit: true, use: true, manage: true },
    next_runs: [],
    scheduler: { state: 'applied', desired_revision: 3, applied_revision: 3 },
  });
  expect({ ...form, enabled: false }).toEqual({ ...input, enabled: false });
  expect(issuesFor(form, true, true)).toEqual([]);
});

it.each(['@hourly', 'TZ=UTC 8 * * *', 'CRON_TZ=UTC 0 8 * * *', '0 0 8 * * *', '0 8 * *'])(
  'отклоняет %s до отправки',
  (cron) => {
    expect(issuesFor({ ...input, cron }, true, true)).toMatchObject([{ key: 'cron' }]);
  },
);

it('считает длину имени в символах и отклоняет управляющие знаки', () => {
  const name = '🚀'.repeat(128);
  expect(issuesFor({ ...input, name }, true, true)).toEqual([]);
  for (const invalid of [' ', ' утро', 'утро\n', 'а\0б', name + 'а']) {
    expect(issuesFor({ ...input, name: invalid }, true, true)).toMatchObject([{ key: 'name' }]);
  }
});
