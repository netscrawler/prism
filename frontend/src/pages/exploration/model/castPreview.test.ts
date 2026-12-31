import { expect, it } from 'vitest';
import { castPreview } from './castPreview';

it('показывает слияние разных ключей и отказы на всём отборе', () => {
  const rows = [
    ...Array.from({ length: 501 }, () => ['001']),
    [null],
    ['1'],
    ['1.0'],
    ['ошибка'],
    [''],
  ];
  expect(castPreview(rows, 0, 'string', 'number')).toEqual({
    merged: ['001', '1', '1.0'],
    errors: ['ошибка', ''],
  });
  expect(castPreview(rows, 0, 'string', 'integer').errors).toContain('1.0');
  expect(castPreview([['1.0'], ['1'], ['01']], 0, 'number', 'number').merged).toEqual([]);
  expect(
    castPreview([['123456789012345.67'], ['123456789012345.68']], 0, 'string', 'number').merged,
  ).toEqual([]);
});
