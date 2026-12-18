import { Link } from 'react-router';
import { useSession } from '../../../entities/session';
import type { Me } from '../../../shared/api';
import { Sessions } from './Sessions';
import styles from './Profile.module.css';

const roles: Record<Me['role'], string> = {
  admin: 'Администратор',
  editor: 'Редактор',
  viewer: 'Зритель',
};

const permissions: Record<Me['permissions'][number], string> = {
  manage_delivery: 'Управление доставкой',
  publish_reports: 'Публикация отчётов',
};

export function Profile({ onLogout, onSessionEnded, onSessionUncertain }: {
  onLogout: () => void;
  onSessionEnded: () => void;
  onSessionUncertain: (requestId?: string | null) => void;
}) {
  const me = useSession();
  const isAD = me.source === 'ldap';
  const source = me.source === 'local' ? 'Локальная учётная запись' : isAD ? 'Active Directory' : me.source;

  return (
    <div className={styles.profile}>
      <section aria-labelledby="profile-title">
        <h2 id="profile-title">Профиль</h2>
        <dl className={styles.facts}>
          <dt>Логин</dt><dd>{me.login}</dd>
          <dt>Имя</dt><dd>{me.display_name || 'Не указано'}</dd>
          {me.email && <><dt>Почта</dt><dd>{me.email}</dd></>}
          <dt>Источник</dt><dd>{source}</dd>
          <dt>Роль</dt><dd>{roles[me.role]}</dd>
          <dt>Полномочия</dt>
          <dd>{me.role === 'admin' ? 'Полный доступ' : me.permissions.length
            ? <ul>{me.permissions.map((permission) => <li key={permission}>{permissions[permission]}</li>)}</ul>
            : 'Дополнительных полномочий нет'}</dd>
          <dt>Группы</dt>
          <dd>{me.groups.length
            ? <ul>{me.groups.map((group) => <li key={group}>{group}</li>)}</ul>
            : 'Нет групп'}</dd>
          <dt>Telegram</dt><dd>{me.telegram_linked ? 'Привязан' : 'Не привязан'}</dd>
        </dl>
        {isAD && <p>Пароль меняется в корпоративной учётной записи.</p>}
        <div className={styles.actions}>
          {me.source === 'local' && <Link to="/password">Сменить пароль</Link>}
          <button type="button" onClick={onLogout}>Выйти</button>
        </div>
      </section>
      <Sessions accountId={me.id} onSessionEnded={onSessionEnded} onSessionUncertain={onSessionUncertain} />
    </div>
  );
}
