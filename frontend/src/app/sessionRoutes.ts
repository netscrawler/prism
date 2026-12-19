import type { SessionState } from '../entities/session';
import type { Me } from '../shared/api';
import { routePattern } from '../shared/routes';
import { navigation, permittedPage } from './Router';

export function isShellPath(path: string): boolean {
  const pattern = routePattern(path);
  // F01 сохраняет закладку на отчёт, включая завершающий слеш, до подключения каталога.
  if (path.endsWith('/') && path !== '/') return routePattern(path.slice(0, -1)) === '/reports/:id';
  return (
    path === '/' ||
    path === '/login' ||
    pattern === '/reports/:id' ||
    navigation.some((page) => page.path === pattern)
  );
}

export function sessionReturnPath(path: unknown, me: Me): string | undefined {
  if (typeof path === 'string' && permittedPage(path, me)) return path;
}

export function sessionPage(path: string, session: SessionState) {
  if (!isShellPath(path)) return 'not-found';
  switch (session.status) {
    case 'checking':
      return 'checking';
    case 'unavailable':
      return 'unavailable';
    case 'guest':
      return 'login';
    case 'restricted':
      return 'password';
    case 'authenticated': {
      const page = permittedPage(path, session.me);
      if (page) return page.action;
      return 'redirect';
    }
  }
}
