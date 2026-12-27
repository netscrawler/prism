import { useState } from 'react';
import type { Connection, ConnectionInputWritable } from '../../../shared/api';
import { SecretField } from '../../../shared/ui/SecretField';
import styles from '../../../shared/ui/ResourceForm.module.css';

export function Postgres({
  connection,
  generations,
}: {
  connection?: Connection;
  generations: Record<string, number>;
}) {
  const pg = connection?.postgres;
  const [replace, setReplace] = useState(false);
  const opaque = connection && !pg;
  return (
    <>
      {opaque && (
        <label>
          Сохранённые реквизиты PostgreSQL
          <select name="pgMode" onChange={(e) => setReplace(e.target.value === 'replace')}>
            <option value="keep">Сохранить прежнее</option>
            <option value="replace">Заменить все параметры подключения</option>
          </select>
        </label>
      )}
      {(!opaque || replace) && (
        <>
          <div className={styles.row}>
            <label>
              Хост *<input key={generations.host} name="host" required defaultValue={pg?.host} />
            </label>
            <label>
              Порт *
              <input
                key={generations.port}
                name="port"
                inputMode="numeric"
                required
                defaultValue={pg?.port ?? 5432}
              />
            </label>
          </div>
          <div className={styles.row}>
            <label>
              База данных
              <input
                key={generations.database}
                name="database"
                defaultValue={pg?.database}
                placeholder="Как у пользователя"
              />
            </label>
            <label>
              Режим TLS
              <select key={generations.sslmode} name="sslmode" defaultValue={pg?.sslmode ?? ''}>
                <option value="">Авто (prefer)</option>
                {['disable', 'allow', 'prefer', 'require', 'verify-ca', 'verify-full'].map(
                  (mode) => (
                    <option key={mode}>{mode}</option>
                  ),
                )}
              </select>
            </label>
          </div>
          <div className={styles.row}>
            <label>
              Пользователь *
              <input key={generations.user} name="user" required defaultValue={pg?.user} />
            </label>
            <SecretField
              key={generations.password}
              path="password"
              label="Пароль"
              required={false}
            />
          </div>
          {pg?.has_password && (
            <p>
              Пароль задан. Оставьте поле пустым для сохранения. Для проверки ввода или смены
              назначения введите пароль заново.
            </p>
          )}
        </>
      )}
    </>
  );
}

export function postgresInput(data: FormData, connection: Connection | undefined, test: boolean) {
  const read = (key: string) => String(data.get(key) ?? '');
  const error = (path: string, message: string) => ({ error: { path, message } });
  if (read('pgMode') === 'keep')
    return test ? error('pgMode', 'Проверьте сохранённое подключение или замените реквизиты.') : {};
  const host = read('host'),
    user = read('user'),
    port = Number(read('port')),
    sslmode = read('sslmode'),
    password = read('password');
  if (!host || /[\s/@,?#]/.test(host)) return error('host', 'Укажите хост без порта и протокола.');
  if (!/^\d+$/.test(read('port')) || port < 1 || port > 65535)
    return error('port', 'Укажите порт от 1 до 65535.');
  if (!user.trim()) return error('user', 'Укажите пользователя.');
  const saved = connection?.postgres;
  if (
    !password &&
    saved?.has_password &&
    (test ||
      host !== saved.host ||
      port !== saved.port ||
      sslmode !== saved.sslmode ||
      user !== saved.user)
  )
    return error('password', 'Введите пароль заново.');
  const postgres: ConnectionInputWritable['postgres'] = {
    host,
    port,
    user,
    database: read('database'),
    sslmode: sslmode as NonNullable<ConnectionInputWritable['postgres']>['sslmode'],
    ...(password || read('pgMode') === 'replace' ? { password } : {}),
  };
  return { postgres };
}

export function postgresChanged(form: HTMLFormElement) {
  return Array.from(
    form.querySelectorAll<HTMLInputElement | HTMLSelectElement>(
      '[data-postgres] input,[data-postgres] select',
    ),
  ).some((input) =>
    input instanceof HTMLInputElement
      ? input.value !== input.defaultValue
      : input.value !==
        (Array.from(input.options).find((o) => o.defaultSelected) ?? input.options[0])?.value,
  );
}
