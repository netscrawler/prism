import { KeyRound } from 'lucide-react';
import { useState } from 'react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import type { Me } from '../../../shared/api';
import { Telegram, useTelegramCode } from './Telegram';
import { Tokens, type TokenIssue } from './Tokens';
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

export function Avatar({ me }: { me: Me }) {
  const name = me.display_name.trim() || me.login;
  const initials = name.split(/\s+/, 2).map((part) => Array.from(part)[0]).join('').toUpperCase();
  return <span aria-hidden="true" className={styles.avatar}>{initials}</span>;
}

export function Profile({ onSessionEnded, onSessionUncertain }: {
  onSessionEnded: () => void;
  onSessionUncertain: (requestId?: string | null) => void;
}) {
  const { state } = useSessionState();
  const me = state.status === 'authenticated' ? state.me : undefined;
  // Пока проверяем ту же сессию, выдача остаётся в памяти страницы, вне DOM.
  const [issue, setIssue] = useState<TokenIssue>();
  const telegram = useTelegramCode(me?.telegram_linked);
  if (!me) return null;
  const isAD = me.source === 'ldap';
  const source = me.source === 'local' ? 'Локальная учётная запись' : isAD ? 'Active Directory' : me.source;

  return (
    <div className={styles.profile}>
      <header className={styles.identity}>
        <Avatar me={me} />
        <div>
          <h2><span className={styles.visuallyHidden}>Профиль </span>{me.display_name || me.login}</h2>
          {me.display_name && <p>{me.login}</p>}
        </div>
        {me.source === 'local' && (
          <Link to="/password"><KeyRound size={13} aria-hidden="true" />Сменить пароль</Link>
        )}
      </header>
      <div className={styles.columns}>
        <section>
          <h3>Учётная запись</h3>
          <dl className={styles.facts}>
            {me.email && <><dt>Почта</dt><dd>{me.email}</dd></>}
            <dt>Источник</dt><dd>{source}</dd>
            <dt>Telegram</dt>
            <Telegram {...telegram} />
          </dl>
          {isAD && <p>Пароль меняется в корпоративной учётной записи.</p>}
        </section>
        <section>
          <h3>Доступ</h3>
          <dl className={styles.facts}>
            <dt>Роль</dt><dd>{roles[me.role]}</dd>
            <dt>Полномочия</dt>
            <dd>{me.role === 'admin' ? 'Полный доступ'
              : me.permissions.map((permission) => permissions[permission]).join(', ') || 'Дополнительных полномочий нет'}</dd>
            <dt>Группы</dt><dd>{me.groups.join(', ') || 'Нет групп'}</dd>
          </dl>
        </section>
      </div>
      <Sessions accountId={me.id} onSessionEnded={onSessionEnded} onSessionUncertain={onSessionUncertain} />
      <Tokens issue={issue} setIssue={setIssue} />
    </div>
  );
}
