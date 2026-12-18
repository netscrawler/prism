import tseslint from 'typescript-eslint';
import { boundaries } from './eslint-fsd.js';

export default tseslint.config(
  { ignores: ['playwright-report/**', 'test-results/**'] },
  tseslint.configs.recommended,
  {
    files: ['src/**/*.{ts,tsx}'],
    plugins: { fsd: { rules: { boundaries } } },
    rules: { 'fsd/boundaries': 'error' },
  },
);
