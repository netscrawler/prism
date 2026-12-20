import { lazy } from 'react';
import { can, type Action } from '../entities/session';
import type { Me } from '../shared/api';
import { routePattern, type Path } from '../shared/routes';

export const Login = lazy(async () => ({ default: (await import('../pages/auth')).Login }));
export const Password = lazy(async () => ({ default: (await import('../pages/auth')).Password }));
export const Profile = lazy(async () => ({ default: (await import('../pages/profile')).Profile }));

export const Catalog = lazy(async () => ({
  default: (await import('../pages/report-catalog')).Catalog,
}));
export const Report = lazy(async () => ({
  default: (await import('../pages/report-view')).Report,
}));

export const Editor = lazy(async () => ({
  default: (await import('../pages/report-editor')).Editor,
}));
export const Access = lazy(async () => ({
  default: (await import('../pages/report-access')).Access,
}));
export const Versions = lazy(async () => ({
  default: (await import('../pages/report-versions')).Versions,
}));
export const Connections = lazy(async () => ({
  default: (await import('../pages/connections')).Connections,
}));
export const Secrets = lazy(async () => ({
  default: (await import('../pages/secrets')).Secrets,
}));
export const Recipients = lazy(async () => ({
  default: (await import('../pages/recipients')).Recipients,
}));
export const AlertRules = lazy(async () => ({
  default: (await import('../pages/alert-rules')).AlertRules,
}));
export const Audit = lazy(async () => ({ default: (await import('../pages/audit')).Audit }));
export const System = lazy(async () => ({ default: (await import('../pages/system')).System }));
export const Users = lazy(async () => ({ default: (await import('../pages/users')).Users }));
export const Mappings = lazy(async () => ({
  default: (await import('../pages/directory')).Mappings,
}));
export const Tombstones = lazy(async () => ({
  default: (await import('../pages/directory')).Tombstones,
}));
export const Groups = lazy(async () => ({ default: (await import('../pages/groups')).Groups }));
export const Crons = lazy(async () => ({ default: (await import('../pages/crons')).Crons }));
export const Chats = lazy(async () => ({ default: (await import('../pages/chats')).Chats }));
export const Scripts = lazy(async () => ({ default: (await import('../pages/scripts')).Scripts }));
export const Journal = lazy(async () => ({ default: (await import('../pages/runs')).Journal }));
export const Run = lazy(async () => ({ default: (await import('../pages/run-details')).Run }));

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
  { path: '/reports', label: 'Отчёты', action: 'reports' },
  { path: '/connections', label: 'Подключения', action: 'read_resources' },
  { path: '/secrets', label: 'HTTP-секреты', action: 'read_resources' },
  { path: '/recipients', label: 'Получатели', action: 'read_delivery' },
  { path: '/crons', label: 'Расписания', action: 'read_delivery' },
  { path: '/alert-rules', label: 'Оповещения', action: 'read_delivery' },
  { path: '/chats', label: 'Чаты', action: 'read_delivery' },
  { path: '/scripts', label: 'Скрипты Lua', action: 'read_resources' },
  { path: '/runs', label: 'Запуски', action: 'own_runs' },
  { path: '/users', label: 'Учётные записи', action: 'administration' },
  { path: '/groups', label: 'Группы доступа', action: 'administration' },
  { path: '/ldap-mappings', label: 'Сопоставления AD', action: 'administration' },
  { path: '/ldap-tombstones', label: 'Запреты входа', action: 'administration' },
  { path: '/audit', label: 'Аудит', action: 'administration' },
  { path: '/system', label: 'Состояние системы', action: 'administration' },
] as const satisfies readonly Page[];

export const pages = [
  ...navigation,
  { path: '/users/new', label: 'Новая учётная запись', action: 'administration' },
  { path: '/users/:id', label: 'Учётная запись', action: 'administration' },
  { path: '/groups/new', label: 'Новая группа', action: 'administration' },
  { path: '/ldap-mappings/new', label: 'Новое сопоставление', action: 'administration' },
  { path: '/ldap-mappings/:id', label: 'Сопоставление AD', action: 'administration' },
  { path: '/groups/:id', label: 'Группа доступа', action: 'administration' },
  { path: '/connections/new', label: 'Новое подключение', action: 'manage_resources' },
  { path: '/connections/:id', label: 'Подключение', action: 'read_resources' },
  { path: '/secrets/new', label: 'Новый HTTP-секрет', action: 'manage_resources' },
  { path: '/secrets/:id', label: 'HTTP-секрет', action: 'read_resources' },
  { path: '/recipients/new', label: 'Новый получатель', action: 'manage_delivery' },
  { path: '/crons/new', label: 'Новое расписание', action: 'manage_delivery' },
  { path: '/crons/:id', label: 'Расписание', action: 'read_delivery' },
  { path: '/alert-rules/new', label: 'Новое правило', action: 'manage_delivery' },
  { path: '/alert-rules/:id', label: 'Правило оповещений', action: 'read_delivery' },
  { path: '/chats/new', label: 'Новый чат', action: 'manage_delivery' },
  { path: '/recipients/:id', label: 'Получатель', action: 'read_delivery' },
  { path: '/chats/:id', label: 'Чат', action: 'read_delivery' },
  { path: '/scripts/new', label: 'Новый скрипт Lua', action: 'manage_resources' },
  { path: '/scripts/:id', label: 'Скрипт Lua', action: 'read_resources' },
  { path: '/reports/new', label: 'Новый отчёт', action: 'edit_reports' },
  { path: '/reports/:id/edit', label: 'Редактор отчёта', action: 'edit_reports' },
  { path: '/reports/:id/access', label: 'Доступ к отчёту', action: 'report_access' },
  { path: '/reports/:id/links', label: 'Публичные ссылки', action: 'report_access' },
  { path: '/reports/:id/versions', label: 'История версий', action: 'edit_reports' },
  { path: '/reports/:id/versions/:version', label: 'История версий', action: 'edit_reports' },
  { path: '/runs/:id', label: 'Запуск', action: 'own_runs' },
  { path: '/reports?archived=true', label: 'Архив', action: 'edit_reports' },
  { path: '/reports/:id', label: 'Отчёт', action: 'reports' },
  { path: '/reports/:id/dashboards/:node', label: 'Отчёт', action: 'reports' },
  { path: '/reports/:id/dashboards/:node/versions/:runId', label: 'Отчёт', action: 'reports' },
] as const satisfies readonly Page[];

export function permittedPage(path: unknown, me: Me, available: readonly Page[] = pages) {
  if (me.must_change_password) return;
  const pattern = routePattern(path);
  return available.find((page) => page.path === pattern && can(me, page.action));
}
