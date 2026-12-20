import { CircleCheck, CircleMinus, LockKeyhole } from 'lucide-react';
import type { User } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';

export const roles = {
  admin: 'Администратор',
  editor: 'Редактор',
  viewer: 'Зритель',
  none: 'Без роли',
};
export const permissions = {
  publish_reports: 'Публикация отчётов',
  manage_delivery: 'Управление доставкой',
};

export function Access({ user }: { user: User }) {
  return (
    <>
      {roles[user.role]}
      <br />
      {user.permissions.map((p) => permissions[p]).join(', ') || 'Нет полномочий'}
      <br />
      Группы: {user.groups.map((g) => g.name).join(', ') || 'нет'}
    </>
  );
}

export function Status({ user }: { user: User }) {
  const Icon = user.disabled ? CircleMinus : CircleCheck;
  return (
    <>
      <Icon size={13} aria-hidden /> {user.disabled ? 'Отключена' : 'Включена'}
      <br />
      {user.locked ? (
        <>
          <LockKeyhole size={13} aria-hidden /> Временная блокировка
        </>
      ) : (
        'Без блокировки'
      )}
      <br />
      Telegram {user.telegram_linked ? 'привязан' : 'не привязан'}
    </>
  );
}

export function LastLogin({ user }: { user: User }) {
  return user.last_login_at ? (
    <time dateTime={user.last_login_at}>
      {new Date(user.last_login_at).toLocaleString('ru-RU', {
        dateStyle: 'short',
        timeStyle: 'long',
      })}
    </time>
  ) : (
    'Не входил'
  );
}

export function UserInfo({ user }: { user: User }) {
  return (
    <dl className={styles.values}>
      <dt>Логин</dt>
      <dd>
        {user.login} · {user.source === 'local' ? 'Локальная' : 'LDAP'}
      </dd>
      <dt>Имя</dt>
      <dd>{user.display_name || '—'}</dd>
      <dt>Почта</dt>
      <dd>{user.email || '—'}</dd>
      <dt>Доступ</dt>
      <dd>
        <Access user={user} />
      </dd>
      <dt>Состояние</dt>
      <dd>
        <Status user={user} />
      </dd>
      <dt>Последний вход</dt>
      <dd>
        <LastLogin user={user} />
      </dd>
    </dl>
  );
}
