import { expect, it } from 'vitest';
import { transform } from './columns';
import { exportSuffix, resultSummary } from './completeness';

const source = {
  name: 'orders',
  columns: [{ name: 'amount', type: 'integer' }],
  rows: [[1], [1], [2]],
  row_limit: 3,
  completeness: 'complete' as const,
};

it('различает полный и усечённый ответы одного размера и старый снимок', () => {
  const part = { ...source, completeness: 'truncated' as const };
  const old = { columns: source.columns, rows: source.rows };
  expect(resultSummary(source)).toBe('Результат полный · Получено 3 · Лимит 3');
  expect(resultSummary(part)).toBe('Результат усечён · Получено 3 · Лимит 3');
  expect(resultSummary(old)).toBe('Полнота неизвестна · Получено 3');
  expect(exportSuffix(source)).toBe('');
  expect(exportSuffix(source, old)).toBe('-unknown');
  expect(exportSuffix(old, part)).toBe('-truncated');
});

it('фильтр не доказывает полноту и не меняет исходный объём', () => {
  const data = { ...source, completeness: 'unknown' as const };
  const { table } = transform(data, [{ op: 'keep', column: 0, value: 1 }]);
  expect(table.rows).toHaveLength(2);
  expect(exportSuffix(table)).toBe('-unknown');
  expect(resultSummary(data)).toBe('Полнота неизвестна · Получено 3 · Лимит 3');
});
