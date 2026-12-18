import type { SessionState } from '../entities/session';

const reportPath = /^\/reports\/[0-9A-Fa-f-]+\/?$/;

export function isShellPath(pathname: string): boolean {
  return ['/', '/login', '/password', '/profile'].includes(pathname) || reportPath.test(pathname);
}

export function sessionReturnPath(path: unknown): string | undefined {
  return path === '/profile' ? path : undefined;
}

export function sessionPage(path: string, session: SessionState) {
  if (!isShellPath(path)) return 'not-found';
  switch (session.status) {
    case 'checking': return 'checking';
    case 'unavailable': return 'unavailable';
    case 'guest': return 'login';
    case 'restricted': return 'password';
    case 'authenticated':
      if (path === '/profile') return 'profile';
      if (path === '/password' && session.me.source === 'local') return 'password';
      return 'redirect';
  }
}
