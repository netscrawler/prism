import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  apiError,
  deleteLdapTombstone,
  listLdapTombstones,
  type LdapTombstone,
} from '../../../shared/api';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import styles from '../../../shared/ui/Resource.module.css';
import { DirectoryList } from './DirectoryList';

export function Tombstones() {
  const { version, clearFailure } = useSessionState();
  const client = useQueryClient();
  const [target, setTarget] = useState<LdapTombstone>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [failure, setFailure] = useState<ReturnType<typeof apiError>>();
  async function remove(id: string) {
    setTarget(undefined);
    setBusy(true);
    clearFailure('/api/v1/ldap-tombstones/' + id);
    const response = await deleteLdapTombstone({ path: { id } }).catch((error) => ({
      error,
      response: undefined,
    }));
    if (response.response?.status === 204)
      setMessage('Запрет снят. Прежняя учётная запись не восстановлена.');
    else setFailure(apiError(response));
    await client.resetQueries({ queryKey: ['ldap-tombstones', version] });
    setBusy(false);
  }
  return (
    <section className={styles.page}>
      <header className={styles.row}>
        <h2>Запреты повторного входа</h2>
      </header>
      <p>Удалённые учётные записи AD. Пока действует запрет, войти повторно нельзя.</p>
      {failure && <CommandError failure={failure} />}
      {message && <p role="status">{message}</p>}
      <DirectoryList<LdapTombstone>
        resource="ldap-tombstones"
        load={listLdapTombstones}
        busy={busy}
        empty="Запретов нет."
      >
        {(rows) => (
          <table className={styles.list}>
            <thead>
              <tr>
                <th>Логин и GUID</th>
                <th>Когда и кем удалена учётная запись</th>
                <th>Действие</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((item) => (
                <tr key={item.id}>
                  <td>
                    {item.login}
                    <div>
                      <code>{item.object_guid}</code>
                    </div>
                  </td>
                  <td>
                    <time dateTime={item.deleted_at}>
                      {new Date(item.deleted_at).toLocaleString('ru-RU', {
                        dateStyle: 'short',
                        timeStyle: 'long',
                      })}
                    </time>
                    <div>{item.deleted_by ?? 'Автор неизвестен'}</div>
                  </td>
                  <td>
                    <button
                      className={styles.delete}
                      disabled={busy}
                      onClick={() => {
                        setFailure(undefined);
                        setMessage('');
                        setTarget(item);
                      }}
                    >
                      Снять запрет
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </DirectoryList>
      {target && (
        <Confirm
          title="Снять запрет повторного входа?"
          action="Снять запрет"
          onCancel={() => setTarget(undefined)}
          onConfirm={() => void remove(target.id)}
        >
          <p>
            {target.login} · {target.object_guid}
          </p>
          Новый вход возможен по действующим правилам AD. Прежняя учётная запись и её ID не
          восстановятся.
        </Confirm>
      )}
    </section>
  );
}
