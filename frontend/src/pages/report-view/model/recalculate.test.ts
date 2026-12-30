import { expect, it, vi } from 'vitest';
import { recalculate } from './recalculate';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://prism.test/')));

const city = {
  name: 'city',
  type: 'string',
  required: false,
  has_options: false,
  default: 'Все',
} as const;
const form = { fields: [city], zone: 'Europe/Moscow', presets: ['today'] };
const period = {
  from: '2026-12-29T21:00:00.123456789Z',
  to: '2026-12-30T21:00:00Z',
  timezone: 'UTC',
  preset: 'yesterday' as const,
};

it('сохраняет точный период, 0, false и int64', () => {
  const fields = (['integer', 'integer', 'boolean'] as const).map((type, i) => ({
    ...city,
    name: 'p' + i,
    type,
    default: undefined,
  }));
  const result = recalculate(
    { ...form, fields },
    { period, params: { p0: 0n, p1: 9007199254740993n, p2: false } },
  );
  expect(result.input.values).toEqual({ p0: '0', p1: '9007199254740993', p2: 'false' });
  expect(result.input.draft).toMatchObject({
    preset: 'custom',
    fromExact: period.from,
    toExact: period.to,
  });
  expect(result.removed).toEqual([]);
});

it('не подставляет умолчания при пропуске, смене типа или удалении параметра', () => {
  for (const params of [{ old: 'Самара' }, { old: 'Самара', city: 42n }]) {
    const result = recalculate(form, { params, period: null });
    expect(result.removed).toEqual(['old']);
    expect(result.fields[0]?.required).toBe(true);
    expect(result.input.values.city).toBeUndefined();
    expect(result.input.draft.preset).toBe('custom');
  }
});

it('оставляет ручной период, когда браузер не знает зону отчёта', () => {
  const result = recalculate(
    { ...form, zone: 'posix/Europe/Moscow' },
    { period, params: { city: 'Самара' } },
  );
  expect(result.input.draft).toMatchObject({ preset: 'custom', from: '', to: '' });
});
