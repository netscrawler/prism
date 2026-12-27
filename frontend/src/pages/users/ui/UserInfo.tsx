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
export const roleDetails = {
  admin: 'Полный доступ. Публикация отчётов и управление доставкой входят в роль.',
  editor: 'Создание отчётов, выполнение SQL и Lua. Действия зависят от прав на объект.',
  viewer: 'Просмотр доступных активных отчётов и получение результатов.',
  none: 'Вход закрыт.',
};

export function Access({ user }: { user: User }) {
  return (
    <>
      <strong>{roles[user.role]}</strong>
      <div>{roleDetails[user.role]}</div>
      {user.role === 'editor' && (
        <div>
          {user.permissions.length
            ? 'Дополнительно — ' + user.permissions.map((p) => permissions[p]).join(', ')
            : 'Дополнительных полномочий нет'}
        </div>
      )}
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
      {user.display_name && (
        <>
          <dt>Имя</dt>
          <dd>{user.display_name}</dd>
        </>
      )}
      {user.email && (
        <>
          <dt>Почта</dt>
          <dd>{user.email}</dd>
        </>
      )}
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
