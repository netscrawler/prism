import { lazy } from 'react';
import { can, type Action } from '../entities/session';
import type { Me } from '../shared/api';
import { routePattern, type Path } from '../shared/routes';

export const Login = lazy(async () => ({ default: (await import('../pages/auth')).Login }));
export const Password = lazy(async () => ({ default: (await import('../pages/auth')).Password }));
export const Profile = lazy(async () => ({ default: (await import('../pages/profile')).Profile }));

export function NotFound() {
  return (
    <>
      <h1>Страница не найдена</h1>
      <p>Проверьте адрес или вернитесь в кабинет.</p>
      <a href="/">В кабинет</a>
    </>
  );
}

type Page = { path: Path; label: string; action: Action };

export const navigation = [
  { path: '/profile', label: 'Профиль', action: 'profile' },
  { path: '/password', label: 'Пароль', action: 'password' },
] as const satisfies readonly Page[];

export function permittedPage(path: unknown, me: Me, pages: readonly Page[] = navigation) {
  if (me.must_change_password) return;
  const pattern = routePattern(path);
  return pages.find((page) => page.path === pattern && can(me, page.action));
}
