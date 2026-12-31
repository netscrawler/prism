import { useClickOutside, useWindowEvent } from '@mantine/hooks';
import { NavLink } from 'react-router';
import { useId, useState } from 'react';
import { useListReturn, useSessionState } from '../../../entities/session';
import type { Me } from '../../../shared/api';
import { Avatar } from '../../../shared/ui/Avatar';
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

function GroupBadges({ groups }: { groups: NonNullable<Me['group_details']> }) {
  const descriptionId = useId();
  const [hovered, setHovered] = useState<string>();
  const [focused, setFocused] = useState<string>();
  const current = groups.find((group) => group.id === (hovered ?? focused));

  function select(id?: string) {
    setHovered(undefined);
    setFocused(id);
  }

  const ref = useClickOutside<HTMLDivElement>(() => select());
  useWindowEvent('keydown', (event) => {
    if (event.key === 'Escape') select();
  });

  return (
    <div ref={ref} onMouseLeave={() => setHovered(undefined)}>
      <div className={styles.groups}>
        {groups.map(({ id, name }) => (
          <button
            key={id}
            aria-expanded={id === current?.id}
            aria-describedby={id === current?.id ? descriptionId : undefined}
            onMouseEnter={() => setHovered(id)}
            onFocus={() => select(id)}
            onClick={() => select(id)}
            onBlur={() => select()}
          >
            {name}
          </button>
        ))}
      </div>
      {current && (
        <div className={styles.description}>
          <strong>{current.name}</strong>
          <p id={descriptionId}>{current.description || 'Нет описания'}</p>
        </div>
      )}
    </div>
  );
}

export function Profile({
  tokens,
  onSessionEnded,
  onSessionUncertain,
}: {
  tokens: boolean;
  onSessionEnded: () => void;
  onSessionUncertain: (requestId?: string | null) => void;
}) {
  const { state, version } = useSessionState();
  useListReturn(version, state.status === 'authenticated');
  const me = state.status === 'authenticated' ? state.me : undefined;
  // Пока проверяем ту же сессию, выдача остаётся в памяти страницы, вне DOM.
  const [issue, setIssue] = useState<TokenIssue>();
  const telegram = useTelegramCode(me?.telegram_linked);
  if (!me) return null;
  const rights =
    me.role === 'admin'
      ? 'Полный доступ'
      : me.permissions.map((permission) => permissions[permission]).join(', ') ||
        'Дополнительных полномочий нет';
  const isAD = me.source === 'ldap';
  const source =
    me.source === 'local' ? 'Локальная учётная запись' : isAD ? 'Active Directory' : me.source;

  return (
    <div className={styles.profile}>
      <header className={styles.identity}>
        <Avatar name={me.display_name.trim() || me.login} large />
        <div>
          <h2>
            <span className={styles.visuallyHidden}>Профиль </span>
            {me.display_name || me.login}
          </h2>
          {me.display_name && <p>{me.login}</p>}
        </div>
      </header>
      <nav className={styles.tabs} aria-label="Разделы профиля">
        <NavLink to="/profile" end>
          Основное
        </NavLink>
        <NavLink to="/profile/tokens">Токены доступа</NavLink>
      </nav>
      {tokens ? (
        <Tokens
          access={`${me.login} · ${roles[me.role]}. ${rights}`}
          issue={issue}
          setIssue={setIssue}
        />
      ) : (
        <>
          <div className={styles.sections}>
            <section>
              <h3>Учётная запись</h3>
              <dl className={styles.facts}>
                {me.email && (
                  <>
                    <dt>Почта</dt>
                    <dd>{me.email}</dd>
                  </>
                )}
                <dt>Источник</dt>
                <dd>{source}</dd>
              </dl>
              {isAD && <p>Пароль меняется в корпоративной учётной записи.</p>}
            </section>
            <section>
              <h3>Доступ</h3>
              <dl className={styles.facts}>
                <dt>Роль</dt>
                <dd>{roles[me.role]}</dd>
                <dt>Полномочия</dt>
                <dd>{rights}</dd>
                <dt>Группы</dt>
                <dd>
                  {me.group_details?.length ? (
                    <GroupBadges groups={me.group_details} />
                  ) : (
                    me.groups.join(', ') || 'Нет групп'
                  )}
                </dd>
              </dl>
            </section>
            <section aria-labelledby="accounts-title">
              <h3 id="accounts-title">Привязанные аккаунты</h3>
              <Telegram {...telegram} />
            </section>
          </div>
          <Sessions
            accountId={me.id}
            onSessionEnded={onSessionEnded}
            onSessionUncertain={onSessionUncertain}
          />
        </>
      )}
    </div>
  );
}
