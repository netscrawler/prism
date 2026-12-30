import {
  UserRound,
  KeyRound,
  UsersRound,
  ContactRound,
  Network,
  Cable,
  Workflow,
  ScrollText,
  Activity,
  Files,
  Database,
  Telescope,
  LayoutDashboard,
  House,
  History,
  ChevronRight,
  MessageSquare,
  CalendarClock,
  Bell,
  Send,
  type LucideIcon,
} from 'lucide-react';
import { lazy } from 'react';
import { can, type Action } from '../entities/session';
import type { Me } from '../shared/api';
import { routePattern, type Path } from '../shared/routes';

export const Login = lazy(async () => ({ default: (await import('../pages/auth')).Login }));
export const Password = lazy(async () => ({ default: (await import('../pages/auth')).Password }));
export const Profile = lazy(async () => ({ default: (await import('../pages/profile')).Profile }));

export const Home = lazy(async () => ({ default: (await import('../pages/home')).Home }));
export const Catalog = lazy(async () => ({
  default: (await import('../pages/report-catalog')).Catalog,
}));
export const DatasetWorkspace = lazy(async () => ({
  default: (await import('../pages/report-editor')).DatasetWorkspace,
}));
export const PublicViewer = lazy(async () => ({
  default: (await import('../pages/dashboards')).PublicViewer,
}));
export const Dashboards = lazy(async () => ({
  default: (await import('../pages/dashboards')).Dashboards,
}));
export const Exploration = lazy(async () => ({
  default: (await import('../pages/exploration')).Exploration,
}));
export const Datasets = lazy(async () => ({
  default: (await import('../pages/datasets')).Datasets,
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
export const Integrations = lazy(async () => ({
  default: (await import('../pages/integrations')).Integrations,
}));
export const Audit = lazy(async () => ({ default: (await import('../pages/audit')).Audit }));
export const System = lazy(async () => ({ default: (await import('../pages/system')).System }));
export const Users = lazy(async () => ({ default: (await import('../pages/users')).Users }));
export const Mappings = lazy(async () => ({
  default: (await import('../pages/directory')).Mappings,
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

export type MenuItem = Page & { icon: LucideIcon };

export const personal: MenuItem[] = [
  { path: '/profile', icon: UserRound, label: 'Профиль', action: 'profile' },
  { path: '/password', icon: KeyRound, label: 'Пароль', action: 'password' },
];

const connections: MenuItem = {
  path: '/connections',
  icon: Cable,
  label: 'Подключения',
  action: 'read_resources',
};

export const administration: MenuItem[] = [
  { path: '/users', icon: UsersRound, label: 'Учётные записи', action: 'administration' },
  { path: '/groups', icon: ContactRound, label: 'Группы доступа', action: 'administration' },
  { path: '/ldap-mappings', icon: Network, label: 'Сопоставления AD', action: 'administration' },
  connections,
  {
    path: '/integrations',
    icon: Workflow,
    label: 'Настройки интеграций',
    action: 'administration',
  },
  { path: '/audit', icon: ScrollText, label: 'Аудит', action: 'administration' },
  { path: '/system', icon: Activity, label: 'Состояние системы', action: 'administration' },
];

export const workMenu: { label: string; items: MenuItem[] }[] = [
  {
    label: 'Работа',
    items: [
      { path: '/', icon: House, label: 'Главная', action: 'reports' },
      { path: '/reports', icon: Files, label: 'Отчёты', action: 'reports' },
      { path: '/dashboards', icon: LayoutDashboard, label: 'Дашборды', action: 'reports' },
      { path: '/datasets', icon: Database, label: 'Наборы данных', action: 'reports' },
      { path: '/exploration', icon: Telescope, label: 'Исследование', action: 'reports' },
      { path: '/runs', icon: History, label: 'Запуски', action: 'own_runs' },
    ],
  },
  {
    label: 'Ресурсы',
    items: [
      { path: '/scripts', icon: ChevronRight, label: 'Lua', action: 'read_resources' },
      connections,
    ],
  },
  {
    label: 'Доставка',
    items: [
      { path: '/recipients', icon: Send, label: 'Получатели', action: 'read_delivery' },
      { path: '/chats', icon: MessageSquare, label: 'Чаты', action: 'read_delivery' },
      { path: '/crons', icon: CalendarClock, label: 'Расписания', action: 'read_delivery' },
      { path: '/alert-rules', icon: Bell, label: 'Оповещения', action: 'read_delivery' },
    ],
  },
];

export const accountMenu = [
  { label: 'Личное', items: personal },
  { label: 'Администрирование', items: administration },
];

export const pages = [
  { path: '/profile/tokens', label: 'Токены доступа', action: 'profile' },
  ...new Set([...workMenu, ...accountMenu].flatMap((group) => group.items)),
  { path: '/users/new', label: 'Новая учётная запись', action: 'administration' },
  { path: '/users/:id', label: 'Учётная запись', action: 'administration' },
  { path: '/groups/new', label: 'Новая группа', action: 'administration' },
  { path: '/ldap-mappings/new', label: 'Новое сопоставление', action: 'administration' },
  { path: '/ldap-mappings/:id', label: 'Сопоставление AD', action: 'administration' },
  { path: '/groups/:id', label: 'Группа доступа', action: 'administration' },
  { path: '/connections/new', label: 'Новое подключение', action: 'read_resources' },
  { path: '/connections/:id', label: 'Подключение', action: 'read_resources' },
  { path: '/secrets', label: 'HTTP-авторизация', action: 'read_resources' },
  { path: '/secrets/new', label: 'Новый HTTP-секрет', action: 'read_resources' },
  { path: '/secrets/:id', label: 'HTTP-секрет', action: 'read_resources' },
  { path: '/recipients/new', label: 'Новый получатель', action: 'manage_delivery' },
  { path: '/crons/new', label: 'Новое расписание', action: 'manage_delivery' },
  { path: '/crons/:id', label: 'Расписание', action: 'read_delivery' },
  { path: '/alert-rules/new', label: 'Новое правило', action: 'manage_delivery' },
  { path: '/alert-rules/:id', label: 'Правило оповещений', action: 'read_delivery' },
  { path: '/recipients/:id', label: 'Получатель', action: 'read_delivery' },
  { path: '/chats/:id', label: 'Чат', action: 'read_delivery' },
  { path: '/scripts/new', label: 'Новый скрипт Lua', action: 'read_resources' },
  { path: '/scripts/:id', label: 'Скрипт Lua', action: 'read_resources' },
  { path: '/dashboards/:id', label: 'Дашборд', action: 'reports' },
  { path: '/datasets/new', label: 'Новый набор данных', action: 'edit_reports' },
  { path: '/datasets/:id/edit', label: 'Редактор набора', action: 'reports' },
  { path: '/datasets/:id', label: 'Набор данных', action: 'reports' },
  { path: '/datasets/:id/parameters', label: 'Параметры набора', action: 'reports' },
  { path: '/datasets/:id/data', label: 'Данные набора', action: 'reports' },
  { path: '/datasets/:id/refresh', label: 'Обновление набора', action: 'reports' },
  { path: '/datasets/:id/dependencies', label: 'Зависимости набора', action: 'reports' },
  { path: '/datasets/:id/history', label: 'История набора', action: 'reports' },
  { path: '/datasets/:id/runs', label: 'Запуски набора', action: 'reports' },
  { path: '/datasets/:id/access', label: 'Доступ к набору', action: 'reports' },
  { path: '/reports/new', label: 'Новый отчёт', action: 'edit_reports' },
  { path: '/reports/:id/edit', label: 'Редактор отчёта', action: 'edit_reports' },
  { path: '/reports/:id/access', label: 'Доступ к отчёту', action: 'report_access' },
  { path: '/reports/:id/links', label: 'Публичные ссылки', action: 'report_access' },
  { path: '/reports/:id/versions', label: 'Версии описания', action: 'edit_reports' },
  { path: '/reports/:id/versions/:version', label: 'Версии описания', action: 'edit_reports' },
  { path: '/runs/:id', label: 'Запуск', action: 'own_runs' },
  { path: '/reports?archived=true', label: 'Архив', action: 'edit_reports' },
  { path: '/reports/:id', label: 'Отчёт', action: 'reports' },
  { path: '/reports/:id/dashboards/:node', label: 'Отчёт', action: 'reports' },
  { path: '/reports/:id/dashboards/:node/versions', label: 'Отчёт', action: 'reports' },
  { path: '/reports/:id/dashboards/:node/versions/:runId', label: 'Отчёт', action: 'reports' },
] as const satisfies readonly Page[];

export function permittedPage(path: unknown, me: Me, available: readonly Page[] = pages) {
  if (me.must_change_password) return;
  const pattern = routePattern(path);
  return available.find((page) => page.path === pattern && can(me, page.action));
}
