import type {
  ConnectionInputWritable,
  Connection,
  ConnectionFieldSchema,
  ConnectionKind,
} from '../../../shared/api';

type Field = {
  path: string;
  type: ConnectionFieldSchema['type'];
  secret: boolean;
  required?: boolean;
  value: string;
};
type Properties = Connection['properties'];
function record(value: unknown): value is Properties {
  return !!value && typeof value === 'object' && !Array.isArray(value);
}

export function duration(path: string) {
  return ['timeout', 'Timeout', 'statement_timeout'].includes(path);
}

function seconds(value: number) {
  const digits = String(Math.abs(value)).padStart(10, '0');
  return (
    (value < 0 ? '-' : '') + digits.slice(0, -9) + ('.' + digits.slice(-9)).replace(/\.?0+$/, '')
  );
}

// При полной замене нельзя молча отбросить неизвестное свойство.
export function connectionFields(
  schema: ConnectionFieldSchema | undefined,
  properties: Properties,
  secrets: Connection['secrets'] = {},
) {
  const fields: Field[] = [];
  function visit(group: ConnectionFieldSchema, values: Properties, prefix: string): boolean {
    const columns = group.properties;
    if (
      group.type !== 'object' ||
      !columns ||
      Object.keys(values).some((key) => !Object.hasOwn(columns, key))
    )
      return false;
    for (const [key, column] of Object.entries(columns)) {
      const value = values[key];
      const path = prefix + key;
      const secret = !!column['x-secret'];
      if (
        !/^[a-zA-Z_]\w*$/.test(key) ||
        key === '__proto__' ||
        (secret && (column.type !== 'string' || value !== undefined))
      )
        return false;
      if (column.type === 'object') {
        if (value != null && !record(value)) return false;
        if (column.properties) {
          if (prefix || !visit(column, value ?? {}, path + '.')) return false;
          continue;
        }
        if (
          path !== 'headers' ||
          column.additionalProperties?.type !== 'string' ||
          column.additionalProperties['x-secret'] ||
          Object.values(value ?? {}).some((v) => typeof v !== 'string')
        )
          return false;
      } else if (
        value != null &&
        (column.type === 'integer' ? !Number.isSafeInteger(value) : typeof value !== column.type)
      )
        return false;
      fields.push({
        path,
        type: column.type,
        secret,
        required: group.required?.includes(key),
        value:
          duration(path) && typeof value === 'number'
            ? seconds(value)
            : column.type === 'object'
              ? ''
              : String(value ?? ''),
      });
    }
    return true;
  }
  if (!schema || !visit(schema, properties, '') || !fields.length) return;
  if (Object.keys(secrets).some((path) => !fields.some((f) => f.secret && f.path === path))) return;
  return fields;
}

export const urlFields = ['url', 'base_url', 'JiraHost', 'domain'];
export const urlHint = 'Укажите абсолютный URL HTTP или HTTPS без логина и пароля.';

export function connectionInput(
  kind: ConnectionKind,
  name: string,
  fields: Field[],
  data: FormData,
  saved: Connection['secrets'] | undefined,
  test: boolean,
):
  | { body: ConnectionInputWritable & { properties: Properties }; error?: never }
  | { error: { path: string; message: string }; body?: never } {
  const error = (path: string, message: string) => ({ error: { path, message } });
  if (!name || name.trim() !== name || Array.from(name).length > 128)
    return error('name', 'Укажите имя до 128 символов без пробелов по краям.');
  const read = (key: string) => String(data.get(key) ?? '');
  const properties: Properties = {};
  const secrets: Record<string, string | null> = {};
  const active: Record<string, boolean> = { ...saved };
  for (const { path, type, secret, required } of fields) {
    const value = read(path);
    if (secret) {
      const action = active[path] ? read('action.' + path) : value ? 'replace' : '';
      if (action === 'replace') {
        if (!value) return error(path, 'Введите новое значение.');
        secrets[path] = value;
        active[path] = true;
      } else if (action === 'clear') {
        secrets[path] = null;
        active[path] = false;
      } else if (test && active[path]) return error(path, 'Для проверки введите секрет заново.');
      if (required && !active[path]) return error(path, 'Укажите обязательный секрет.');
      continue;
    }
    if (type === 'object') {
      const names = data.getAll('headerName').map((n) => String(n).trim());
      const values = data.getAll('headerValue');
      const seen = new Set<string>();
      for (const name of names) {
        const lower = name.toLowerCase();
        if (!lower || seen.has(lower)) return error(path, 'Укажите уникальные имена заголовков.');
        if (
          [
            'authorization',
            'proxy-authorization',
            'cookie',
            read('auth_header').toLowerCase(),
          ].includes(lower)
        )
          return error(path, 'Для авторизации используйте секретное поле.');
        seen.add(lower);
      }
      properties[path] = Object.fromEntries(names.map((name, i) => [name, values[i]]));
      continue;
    }
    if (!value) {
      if (required) return error(path, 'Заполните обязательное поле.');
      continue;
    }
    if (urlFields.includes(path)) {
      const url = URL.parse(value);
      if (
        !/^https?:\/\/[^/\s]/i.test(value) ||
        !url ||
        url.port === '0' ||
        !['https:', 'http:'].includes(url.protocol) ||
        url.username ||
        url.password
      )
        return error(path, urlHint);
    }
    if (duration(path)) {
      const [whole, fraction = ''] = value.split(/[.,]/);
      const ns = Number(whole + fraction.padEnd(9, '0'));
      if (!/^\d+(?:[.,]\d{1,9})?$/.test(value) || !Number.isSafeInteger(ns))
        return error(path, 'Введите от 0 до 9007199,254740991 с, до 9 знаков после запятой.');
      if (path === 'statement_timeout' && (ns % 1e6 !== 0 || ns > 2147483647e6))
        return error(path, 'Введите от 0 до 2147483,647 с с точностью до миллисекунд.');
      properties[path] = ns;
      continue;
    }
    if (type === 'integer' && !Number.isSafeInteger(Number(value)))
      return error(path, 'Укажите целое число в безопасном диапазоне.');
    const result =
      type === 'integer' ? Number(value) : type === 'boolean' ? value === 'true' : value;
    const [parent, child] = path.split('.');
    if (parent && child)
      properties[parent] = { ...(properties[parent] as Properties), [child]: result };
    else properties[path] = result;
  }
  if (kind === 'prometheus') {
    if (read('url') && (read('grafana') || read('datasource_uid')))
      return error('url', 'Выберите прямой URL или доступ через Grafana.');
    if (!read('url') && !read('grafana'))
      return error('grafana', 'Укажите URL или выберите Grafana.');
    if (read('grafana') && !read('datasource_uid'))
      return error('datasource_uid', 'Укажите UID источника Grafana.');
    if (active.bearer_token && (read('basic_auth.user') || active['basic_auth.password']))
      return error('bearer_token', 'Выберите Bearer или Basic.');
  }
  return { body: { name, kind, properties, secrets } };
}
