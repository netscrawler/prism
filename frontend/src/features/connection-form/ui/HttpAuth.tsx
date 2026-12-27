import { useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  getSecret,
  listSecrets,
  pages,
  readError,
  type Connection,
  type EditorDictionaries,
  type SecretMetadata,
} from '../../../shared/api';
import { Reports } from '../../../shared/ui/Reports';
import { SecretField } from '../../../shared/ui/SecretField';
import styles from '../../../shared/ui/ResourceForm.module.css';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { storedAuth } from '../model/httpAuth';

type Props = {
  reportOnly?: boolean;
  connection?: Connection;
  dictionaries: EditorDictionaries;
  draft?: Record<string, string[]>;
};

async function editableCredential(id: string, name: string, signal: AbortSignal) {
  // Доступ на использование сам по себе не даёт права запрашивать карточку.
  const visible = await pages<SecretMetadata>((query) =>
    listSecrets({ query: { ...query, q: name }, signal }),
  );
  if (!visible.some((row) => row.id === id && row.actions.edit && row.actions.use)) return null;
  const result = await getSecret({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  const secret = result.data;
  if (secret.id !== id || !secret.actions.edit || !secret.actions.use || !etag) return null;
  return { secret, etag };
}

export function HttpAuth({ reportOnly, connection, dictionaries, draft }: Props) {
  const { version } = useSessionState();
  const link = connection?.http_credential;
  const stored = storedAuth(connection);
  const [auth, setAuth] = useState(draft?.auth?.[0] ?? stored.auth);
  const [action, setAction] = useState(draft?.http_credential?.[0] ?? stored.action);
  const choices = Object.entries(dictionaries.secret_ids ?? {});
  const canUse = !!(link?.id && link.name && choices.some(([, id]) => id === link.id));
  const { data, error, refetch } = useSourceQuery(
    ['connection-credential', version, link?.id],
    !!auth && canUse,
    (signal) => editableCredential(link!.id!, link!.name!, signal),
  );
  const target = canUse ? data : undefined;
  const prior = auth === stored.auth && stored.action === 'keep';
  const enter = action === 'local' || action === 'create' || (action === 'replace' && !!target);
  const basic = auth === 'basic';
  const property = (key: string) => draft?.[key]?.[0] ?? String(connection?.properties[key] ?? '');

  return (
    <div className={styles.fields}>
      <div className={styles.row}>
        <label>
          Авторизация
          <select
            name="auth"
            value={auth}
            onChange={(event) => {
              const next = event.target.value;
              setAuth(next);
              setAction(next === stored.auth ? stored.action : 'local');
            }}
          >
            <option value="">Без авторизации</option>
            <option value="basic">Basic</option>
            <option value="bearer">Bearer</option>
            <option value="header">Заголовок</option>
          </select>
        </label>
        {auth && (
          <label>
            Реквизиты
            <select
              name="http_credential"
              value={action}
              onChange={(event) => {
                const next = event.target.value;
                if (next === 'clear') {
                  setAuth('');
                  setAction('local');
                } else setAction(next);
              }}
            >
              {prior && <option value="keep">Сохранить прежнее</option>}
              <option value="local">
                {connection ? 'Заменить только здесь' : 'Только это подключение'}
              </option>
              <option value="use">Выбрать существующую авторизацию</option>
              {!reportOnly && <option value="create">Создать общую авторизацию</option>}
              {(target || action === 'replace') && (
                <option value="replace" disabled={!target}>
                  Заменить для всех
                </option>
              )}
              {prior && <option value="clear">Очистить</option>}
            </select>
          </label>
        )}
      </div>
      {auth && (
        <>
          {error && (
            <p role="alert">
              Не удалось проверить доступ к общей замене.{' '}
              <button type="button" onClick={() => void refetch()}>
                Повторить
              </button>
            </p>
          )}
          {auth === 'header' && (
            <label>
              Заголовок авторизации *
              <input name="auth_header" required defaultValue={property('auth_header')} />
            </label>
          )}
          {action === 'keep' && (
            <p>
              {link
                ? 'Общая авторизация · ' + (link.name ?? 'Недоступна')
                : 'Реквизиты заданы только для этого подключения.'}
            </p>
          )}
          {action === 'use' && (
            <label>
              Существующая авторизация *
              <select
                name="http_credential.id"
                required
                defaultValue={property('http_credential.id')}
              >
                <option value="">
                  {choices.length ? 'Выберите авторизацию' : 'Нет доступной авторизации'}
                </option>
                {choices.map(([name, id]) => (
                  <option key={id} value={id}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          )}
          {action === 'create' && (
            <div>
              <label>
                Имя авторизации *
                <input
                  name="http_credential.name"
                  required
                  defaultValue={property('http_credential.name')}
                />
              </label>
              <p>
                Разрешённый хост берётся из базового URL. Доступ другим пользователям можно дать
                после сохранения.
              </p>
            </div>
          )}
          {(enter || (basic && action === 'keep' && !link)) && (
            <div className={styles.row} key={auth + action}>
              {basic && (
                <label>
                  Пользователь *<input name="user" required defaultValue={property('user')} />
                </label>
              )}
              {enter && (
                <SecretField
                  path={basic ? 'password' : 'token'}
                  label={basic ? 'Пароль *' : 'Токен *'}
                  required
                />
              )}
            </div>
          )}
          {action === 'replace' &&
            (target ? (
              <div key={target.etag + ':' + connection?.revision} className={styles.fields}>
                <input type="hidden" name="http_credential.id" value={target.secret.id} />
                <input type="hidden" name="http_credential.host" value={target.secret.host} />
                <input type="hidden" name="http_credential.etag" value={target.etag} />
                <p>
                  Новые запуски всех потребителей «{target.secret.name}» на хосте{' '}
                  {target.secret.host} будут использовать новые реквизиты. Ревизия{' '}
                  {target.secret.revision}.
                </p>
                <Reports reports={target.secret.usages} />
                <label style={{ display: 'flex', alignItems: 'center' }}>
                  <input
                    type="checkbox"
                    name="http_credential.confirm_all"
                    required
                    style={{ width: 'auto' }}
                  />
                  Подтверждаю замену для всех потребителей
                </label>
              </div>
            ) : (
              <p role="alert">Общая замена недоступна. Выберите другое действие.</p>
            ))}
        </>
      )}
    </div>
  );
}
