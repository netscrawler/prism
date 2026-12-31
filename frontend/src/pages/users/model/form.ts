import type { apiError, User, UserUpdate } from '../../../shared/api';
export type Values = Omit<UserUpdate, 'disabled'> & { login: string };
export type Failure = ReturnType<typeof apiError>;
export function values(user?: User): Values {
  return {
    login: user?.login ?? '',
    display_name: user?.display_name ?? '',
    email: user?.email ?? '',
    role: user?.role === 'none' ? 'viewer' : (user?.role ?? 'viewer'),
    permissions: user?.role === 'editor' ? user.permissions : [],
    groups: user?.groups.map((group) => group.id) ?? [],
  };
}
export function update(
  { display_name, email, role, permissions, groups }: Values,
  user: User,
): UserUpdate {
  return {
    display_name,
    email,
    role,
    permissions: role === 'editor' ? permissions : [],
    groups,
    disabled: user.disabled,
  };
}
export function accessWarning(user: User | undefined, input: Values) {
  if (!user || input.role === 'admin') return '';
  const admin = user.role === 'admin';
  const lost = [];
  if (admin) lost.push('управлять кабинетом');
  if (input.role === 'viewer' && (admin || user.role === 'editor'))
    lost.push('редактировать отчёты');
  const next = input.role === 'editor' ? input.permissions : [];
  if ((admin || user.permissions.includes('manage_delivery')) && !next.includes('manage_delivery'))
    lost.push('управлять доставкой');
  const publication =
    (admin || user.permissions.includes('publish_reports')) && !next.includes('publish_reports');
  if (publication) lost.push('публиковать отчёты');
  if (!lost.length) return '';
  return (
    'После сохранения пользователь не сможет ' +
    lost.join(', ') +
    '. ' +
    (publication ? 'Все публичные ссылки пользователя будут отозваны. ' : '') +
    'Предупредите пользователя, что несохранённые правки в открытых формах могут пропасть.'
  );
}
export function changes(a: Values, b: Values) {
  return (Object.keys(a) as (keyof Values)[]).filter((key) => {
    const left = a[key];
    const right = b[key];
    if (Array.isArray(left) && Array.isArray(right)) {
      const ids = new Set<string>(right);
      return left.length !== right.length || left.some((id) => !ids.has(id));
    }
    return left !== right;
  });
}
export function mergeChanges(base: Values, input: Values, current: Values) {
  const next = { ...current };
  for (const key of changes(base, input)) Object.assign(next, { [key]: input[key] });
  if (next.role !== 'editor') next.permissions = [];
  return next;
}
export function issuesFor(input: Values, passwordLength?: number, failure?: Failure) {
  const messages: Record<string, string> = {
    login: 'Введите от 3 до 64 латинских букв, цифр, точек, дефисов или подчёркиваний.',
    display_name: 'Введите имя до 256 символов.',
    email: 'Проверьте почту, до 256 символов.',
    password: 'Введите от 12 до 128 символов.',
    role: 'Проверьте роль.',
    permissions: 'Проверьте полномочия.',
    groups: 'Проверьте выбранные группы.',
  };
  const issues: { key: string; message: string }[] = [];
  function add(key: string) {
    if (!issues.some((i) => i.key === key))
      issues.push({
        key,
        message: Object.hasOwn(messages, key) ? messages[key]! : 'Проверьте данные учётной записи.',
      });
  }
  if (passwordLength !== undefined && !/^[a-z0-9._-]{3,64}$/i.test(input.login.trim()))
    add('login');
  if (!input.display_name.trim() || Array.from(input.display_name).length > 256)
    add('display_name');
  if (Array.from(input.email).length > 256) add('email');
  if (passwordLength !== undefined && (passwordLength < 12 || passwordLength > 128))
    add('password');
  if (failure?.error === 'login_taken') issues.push({ key: 'login', message: 'Логин уже занят.' });
  for (const field of failure?.fields ?? [])
    add((field.path || field.field || '').replace(/^\//, '').split('/')[0] ?? '');
  return issues;
}
export function explain(failure: Failure): Failure {
  if (failure.error === 'last_local_admin')
    return {
      ...failure,
      message:
        'Последний активный локальный администратор должен сохранить доступ. Сначала назначьте другого администратора.',
    };
  if (failure.error === 'self_modification_forbidden')
    return {
      ...failure,
      message: 'Нельзя понизить свою роль, отключить или удалить собственную учётную запись.',
    };
  return failure;
}
