import { expect, it } from 'vitest';
import { parameterDraft } from './draft';
import { displayedPeriod, resolvePeriod } from './period';
import { resolveValues, snapshot } from './values';

it('возвращает применённые условия без подстановки умолчаний и потери точности', () => {
  const fields = (['integer', 'boolean', 'integer', 'string'] as const).map((type, i) => ({
    name: 'p' + i,
    type,
    required: false,
    has_options: false,
    default: i === 3 ? 'Москва' : undefined,
  }));
  const period = { from: '2026-03-01T10:00:00.123456789Z', to: '2026-03-02T10:00:00Z' };
  const applied = {
    draft: displayedPeriod(period, 'UTC'),
    values: { p0: '9007199254740993', p1: 'false', p2: '0', p3: undefined },
  };
  const { values, draft } = parameterDraft({ fields, presets: ['today'] }, applied);
  expect(snapshot(resolveValues(fields, values).params!, resolvePeriod(draft, 'UTC').period)).toBe(
    snapshot('{"p0":9007199254740993,"p1":false,"p2":0}', period),
  );
});
