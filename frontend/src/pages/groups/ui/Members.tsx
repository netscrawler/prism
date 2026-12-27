import { useState } from 'react';
import type { User } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import styles from '../../../shared/ui/Resource.module.css';
import { belongs, type reviewMembers, type Selection } from '../api/members';

function name(user: User) {
  return user.display_name ? user.display_name + ' (' + user.login + ')' : user.login;
}

function membership(current: User | undefined, included: boolean | undefined) {
  if (!current) return 'Недоступна';
  if (included === undefined) return 'Членство не подтверждено';
  return included ? 'В группе' : 'Нет в группе';
}

function Roster({
  title,
  users,
  exclude,
}: {
  title: string;
  users: User[];
  exclude?: (user: User) => void;
}) {
  const [limit, setLimit] = useState(50);
  return (
    <>
      <h4>
        {title} · {users.length}
      </h4>
      {!exclude && <p>Членство из AD задают сопоставления. Изменить его вручную нельзя.</p>}
      {users.length === 0 ? (
        <p>Нет участников.</p>
      ) : (
        <ul>
          {users.slice(0, limit).map((user) => (
            <li key={user.id}>
              {name(user)}
              {exclude && (
                <button aria-label={'Исключить ' + name(user)} onClick={() => exclude(user)}>
                  Исключить
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {users.length > limit && <button onClick={() => setLimit(limit + 50)}>Показать ещё</button>}
    </>
  );
}

type Props = {
  groupId: string;
  groupName: string;
  users: User[];
  changes: ReturnType<typeof reviewMembers>;
  reviewing: boolean;
  onChange: (selection: Selection[]) => void;
};

export function Members({ groupId, groupName, users, changes, reviewing, onChange }: Props) {
  const [search, setSearch] = useState('');
  const [limit, setLimit] = useState(50);
  const [exclude, setExclude] = useState<User>();
  const selected = new Set(changes.map(({ user }) => user.id));
  const members = users.filter((user) => belongs(user, groupId) && !selected.has(user.id));
  const term = search.trim().toLowerCase();
  const candidates = users.filter(
    (user) =>
      user.source === 'local' && !belongs(user, groupId) && name(user).toLowerCase().includes(term),
  );
  function filter(value: string) {
    setSearch(value);
    setLimit(50);
  }
  function toggle(user: User, member: boolean) {
    onChange(
      selected.has(user.id)
        ? changes.filter((item) => item.user.id !== user.id)
        : [...changes, { user, member }],
    );
  }
  return (
    <>
      {!reviewing && groupId !== 'new' && (
        <>
          <Roster
            title="Локальные учётные записи"
            users={members.filter((user) => user.source === 'local')}
            exclude={setExclude}
          />
          <Roster title="Из AD" users={members.filter((user) => user.source === 'ldap')} />
        </>
      )}
      {!reviewing && (
        <div className={styles.filters}>
          <label>
            Имя или логин
            <input type="search" value={search} onChange={(event) => filter(event.target.value)} />
          </label>
          {search && <button onClick={() => filter('')}>Сбросить поиск</button>}
        </div>
      )}
      {changes.length > 0 && (
        <>
          <h4>Изменения состава · {changes.length}</h4>
          <ul>
            {changes.map(({ user, member, current, included }) => (
              <li key={user.id}>
                <div>
                  {member ? 'Добавить' : 'Исключить'} · {name(user)}
                  {reviewing && (
                    <>
                      {' '}
                      — {membership(current, included)}
                      {current && current.revision !== user.revision && (
                        <p>
                          Учётная запись изменилась. Ревизия {user.revision} → {current.revision}.
                          {name(user) !== name(current) && ' Теперь ' + name(current) + '.'}
                          {user.role !== current.role &&
                            ' Роль ' + user.role + ' → ' + current.role + '.'}
                        </p>
                      )}
                    </>
                  )}
                </div>
                <button
                  aria-label={'Снять выбор ' + name(user)}
                  onClick={() => toggle(user, member)}
                >
                  Снять выбор
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      {!reviewing && (
        <>
          {!candidates.length && (
            <p>{term ? 'Никого не найдено.' : 'Нет локальных учётных записей для добавления.'}</p>
          )}
          {candidates.slice(0, limit).map((user) => (
            <label key={user.id}>
              <input
                type="checkbox"
                checked={selected.has(user.id)}
                onChange={() => toggle(user, true)}
              />
              {name(user)}
            </label>
          ))}
          {candidates.length > limit && (
            <button onClick={() => setLimit(limit + 50)}>Показать ещё</button>
          )}
        </>
      )}
      {exclude && (
        <Confirm
          title={'Исключить ' + name(exclude) + ' из группы «' + groupName + '»?'}
          action="Исключить"
          onCancel={() => setExclude(undefined)}
          onConfirm={() => {
            toggle(exclude, false);
            setExclude(undefined);
          }}
        >
          <p>
            После сохранения человек потеряет доступ, который даёт эта группа. Остальные группы
            сохранятся.
          </p>
        </Confirm>
      )}
    </>
  );
}
