import { expect, it } from 'vitest';
import { defaults, resolveValues, snapshot } from './values';
import type { ReportParameterViewer } from '../../../shared/api';
const fields: ReportParameterViewer[] = (
  ['string', 'integer', 'number', 'boolean', 'date', 'datetime', 'string'] as const
).map((type, i) => ({ name: 'p' + i, type, required: i === 0, has_options: false }));
it('передаёт все типы, не меняет точность, пропускает пустое значение', () => {
  const draft = defaults(
    fields.map((f, i) => ({
      ...f,
      default: ['"текст', '9007199254740993', 0, false, '2024-02-29', '2026-03-01T10:00:00+02:00'][
        i
      ],
    })),
  );
  expect(resolveValues(fields, draft).params).toBe(
    '{"p0":"\\"текст","p1":9007199254740993,"p2":0,"p3":false,"p4":"2024-02-29","p5":"2026-03-01T10:00:00+02:00"}',
  );
});
it('собирает все ошибки, различает enum, границы int64 и календаря', () => {
  const result = resolveValues(fields, {
    p1: '9223372036854775808',
    p2: '1e999',
    p3: 'да',
    p4: '2023-02-29',
    p5: '2026-01-01T12:00:00',
  });
  expect(result.params).toBeUndefined();
  expect(Object.keys(result.errors)).toHaveLength(6);
  const limited = [
    { ...fields[1]!, enum: ['9007199254740993'], minimum: '9007199254740992' },
    { ...fields[4]!, maximum: '2026-02-01' },
  ];
  expect(
    resolveValues(limited, { p1: '9007199254740992', p4: '2026-02-02' }).errors,
  ).toHaveProperty('p1');
  expect(resolveValues(limited, { p1: '9007199254740993', p4: '2026-02-01' }).params).toContain(
    '9007199254740993',
  );
});
it('исключает period без периода и сохраняет точное тело для применения', () => {
  const params = '{"id":9007199254740993}';
  expect(snapshot(params)).toBe('{"params":' + params + '}');
  expect(snapshot(params, { preset: 'week' })).toBe(
    '{"period":{"preset":"week"},"params":' + params + '}',
  );
});
it('сравнивает доли секунды с учётом смещения', () => {
  const f = { ...fields[5]!, minimum: '2026-01-01T12:00:00.123900Z' };
  expect(resolveValues([f], { p5: '2026-01-01T13:00:00.123100+01:00' }).params).toBeUndefined();
  expect(resolveValues([f], { p5: '2026-01-01T13:00:00.123900+01:00' }).params).toBeDefined();
});

it('отличает пустую строку из действия от отсутствующего значения', () => {
  const city = { ...fields[0]!, default: 'Омск' };
  expect(resolveValues([city], { p0: '' }).params).toBe('{"p0":""}');
  expect(resolveValues([city], {}).params).toBeUndefined();
});
