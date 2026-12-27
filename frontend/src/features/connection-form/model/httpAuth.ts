import type { Connection, ConnectionInputWritable } from '../../../shared/api';

type AuthBody = Pick<ConnectionInputWritable, 'http_credential' | 'secrets'> &
  Pick<Connection, 'properties'>;

export function storedAuth(connection?: Connection) {
  const auth = String(connection?.properties.auth ?? '');
  const stored =
    connection?.http_credential || connection?.secrets[auth === 'basic' ? 'password' : 'token'];
  return { auth, action: auth && stored ? 'keep' : 'local' };
}

export function httpAuthChanged(form: HTMLFormElement, connection?: Connection) {
  const read = (key: string) =>
    (form.elements.namedItem(key) as HTMLInputElement | null)?.value ?? '';
  const { auth, action } = storedAuth(connection);
  if (read('auth') !== auth) return true;
  if (!auth) return false;
  return (
    read('http_credential') !== action ||
    (auth === 'basic' && read('user') !== String(connection?.properties.user ?? '')) ||
    (auth === 'header' &&
      read('auth_header') !== String(connection?.properties.auth_header ?? '')) ||
    !!read('token') ||
    !!read('password')
  );
}

export function httpAuth(
  data: FormData,
  connection: Connection | undefined,
  test: boolean,
): { body: AuthBody; error?: never } | { error: { path: string; message: string }; body?: never } {
  const read = (key: string) => String(data.get(key) ?? '');
  const error = (path: string, message: string) => ({ error: { path, message } });
  const auth = read('auth');
  const action = read('http_credential');
  const stored = storedAuth(connection);
  const local = { action: 'local' } as const;
  if (!auth)
    return { body: stored.auth ? { properties: {}, http_credential: local } : { properties: {} } };

  const properties: Connection['properties'] = { auth };
  if (auth === 'header') {
    const header = read('auth_header');
    if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(header))
      return error('auth_header', 'Укажите имя заголовка авторизации.');
    properties.auth_header = header;
  }
  const link = connection?.http_credential;
  const id = read('http_credential.id');
  if (action === 'use') {
    if (!id) return error('http_credential.id', 'Выберите доступную авторизацию.');
    return { body: { properties, http_credential: { action, id } } };
  }
  const user = read('user');
  if (action === 'keep') {
    if (
      stored.action !== 'keep' ||
      auth !== stored.auth ||
      read('base_url') !== connection?.properties.base_url ||
      (auth === 'header' && properties.auth_header !== connection?.properties.auth_header) ||
      (auth === 'basic' && !link && user !== (connection?.properties.user ?? ''))
    )
      return error('http_credential', 'Назначение изменилось. Выберите авторизацию заново.');
    if (test)
      return error(
        'http_credential',
        'Для проверки выберите авторизацию или введите реквизиты заново.',
      );
    if (auth === 'basic' && !link) properties.user = user;
    return { body: { properties } };
  }

  const basic = auth === 'basic';
  const key = basic ? 'password' : 'token';
  if (basic && (!user || user.includes(':')))
    return error('user', 'Укажите пользователя без двоеточия.');
  const secret = read(key);
  if (!secret) return error(key, basic ? 'Введите пароль.' : 'Введите токен.');
  if (action === 'local') {
    if (basic) properties.user = user;
    const body: AuthBody = { properties, secrets: { [key]: secret } };
    // Явное local отвязывает общую авторизацию и сбрасывает скрытые поля прежнего режима.
    if (connection) body.http_credential = local;
    return { body };
  }

  const value = basic ? user + ':' + secret : secret;
  if (new TextEncoder().encode(value).length > 65536)
    return error(key, 'Значение авторизации должно занимать до 65536 байт.');
  if (action === 'create') {
    const name = read('http_credential.name');
    if (!name || name !== name.trim() || Array.from(name).length > 128 || /\p{Cc}/u.test(name))
      return error(
        'http_credential.name',
        'Укажите имя до 128 символов без пробелов по краям и управляющих знаков.',
      );
    // URL.host отбрасывает явный стандартный порт, который участвует в привязке секрета.
    const host = /^https?:\/\/([^/?#@\s\\]+)(?:[/?#]|$)/i.exec(read('base_url'))?.[1];
    if (!host) return error('base_url', 'Укажите URL без логина и пароля.');
    return { body: { properties, http_credential: { action, name, host, value } } };
  }
  const etag = read('http_credential.etag');
  const host = read('http_credential.host');
  if (action !== 'replace' || !id || id !== link?.id || !etag || !host)
    return error('http_credential', 'Нет актуальных данных для общей замены. Проверьте доступ.');
  if (read('http_credential.confirm_all') !== 'on')
    return error('http_credential.confirm_all', 'Подтвердите замену для всех потребителей.');
  return {
    body: { properties, http_credential: { action, id, host, value, etag, confirm_all: true } },
  };
}
