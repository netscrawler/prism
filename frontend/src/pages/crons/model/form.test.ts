import { expect, it } from 'vitest';
import { issuesFor, values } from './form';

const input = {
  name: 'Утро',
  description: null,
  enabled: true,
  cron: '0 8 * * MON-FRI',
  event_type: 0,
} as const;

it.each([0, 1] as const)(
  'при отключении сохраняет поля события %i без данных сервера',
  (event_type) => {
    const original = { ...input, event_type };
    const form = values({
      ...original,
      id: '1',
      revision: 2,
      next_runs: [],
      scheduler: { state: 'applied', desired_revision: 3, applied_revision: 3 },
    });
    expect({ ...form, enabled: false }).toEqual({ ...original, enabled: false });
    expect(issuesFor(form, true, true)).toEqual([]);
  },
);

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
