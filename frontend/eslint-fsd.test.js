import { fileURLToPath } from 'node:url';
import { Linter } from 'eslint';
import { expect, it } from 'vitest';
import { boundaries } from './eslint-fsd.js';

const linter = new Linter({ cwd: fileURLToPath(new URL('./', import.meta.url)) });
const config = [
  {
    plugins: { fsd: { rules: { boundaries } } },
    rules: { 'fsd/boundaries': 'error' },
  },
];

it.each([
  ['./model', undefined],
  ['../../features/refine', undefined],
  ['../../features/refine/ui/Widget', 'publicEntry'],
  ['../profile', 'direction'],
  ['../../app/ui', 'direction'],
])('проверяет импорт %s', (target, error) => {
  const [diagnostic] = linter.verify(`import('${target}')`, config, 'src/pages/reports/index.js');
  expect(diagnostic?.messageId).toBe(error);
});
