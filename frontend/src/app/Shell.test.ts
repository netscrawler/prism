import { describe, expect, it } from 'vitest';
import { isShellPath } from './Shell';

describe('маршруты оболочки F01', () => {
  it.each(['/', '/reports/42', '/reports/42/'])('открывает %s', (pathname) => {
    expect(isShellPath(pathname)).toBe(true);
  });

  it.each(['/unknown', '/reports/foo.js', '/reports/42/edit'])('показывает 404 для %s', (pathname) => {
    expect(isShellPath(pathname)).toBe(false);
  });
});
