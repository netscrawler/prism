import { HttpAuth } from './HttpAuth';
import { httpAuth, httpAuthChanged } from '../model/httpAuth';
import { Postgres, postgresChanged, postgresInput } from './Postgres';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type {
  Connection,
  ConnectionKind,
  ConnectionInputWritable,
  EditorDictionaries,
  FieldError,
} from '../../../shared/api';
import { RevisionReview, type RevisionField } from '../../../shared/ui/RevisionReview';
import resource from '../../../shared/ui/Resource.module.css';
import { useUnsavedForm } from '../../../shared/routes';
import { connectionFields, connectionInput, duration, urlFields, urlHint } from '../model/form';
import { kindNames } from '../model/kinds';
import { ConnectionSecret } from './ConnectionSecret';
import styles from '../../../shared/ui/ResourceForm.module.css';

type Props = {
  reportOnly?: boolean;
  connection?: Connection;
  review?: { connection: Connection; etag: string };
  onTransfer?: () => void;
  dictionaries: EditorDictionaries;
  onSubmit: (body: ConnectionInputWritable, test: boolean) => void;
  busy: boolean;
  fields: FieldError[];
  onChange: (remaining: FieldError[]) => void;
  savedCheck: number;
  onAttempt: () => void;
  disableCheck?: boolean;
  disableSave?: boolean;
};

const labels: Record<string, string> = {
  name: 'Имя',
  kind: 'Вид',
  base_url: 'Базовый URL',
  url: 'URL',
  JiraHost: 'URL Jira',
  domain: 'URL Metabase',
  grafana: 'Подключение Grafana',
  datasource_uid: 'UID источника Grafana',
  auth: 'Авторизация',
  auth_header: 'Заголовок авторизации',
  user: 'Пользователь',
  password: 'Пароль',
  'basic_auth.user': 'Пользователь Basic',
  'basic_auth.password': 'Пароль Basic',
  bearer_token: 'Токен Bearer',
  token: 'Токен',
  AuthToken: 'Токен Jira',
  OAuthToken: 'Токен OAuth',
  dsn: 'Параметры PostgreSQL',
  host: 'Хост',
  port: 'Порт',
  database: 'База данных',
  sslmode: 'Режим TLS',
  pgMode: 'Реквизиты',
  http_credential: 'Авторизация',
  read_only: 'Только чтение',
  max_conns: 'Соединения в пуле',
  statement_timeout: 'Ожидание запроса, с',
  timeout: 'Тайм-аут, с',
  Timeout: 'Тайм-аут, с',
  headers: 'Открытые заголовки HTTP',
};

const destination = new Set([
  ...urlFields,
  'headers',
  'basic_auth.user',
  'grafana',
  'datasource_uid',
]);
const fieldOrder = Object.keys(labels);

const defaults: Record<string, string> = {
  max_conns: 'По умолчанию 4',
  statement_timeout: 'По умолчанию 30 с',
  timeout: 'По умолчанию 30 с',
  Timeout: '0 — без ограничения',
};

function Headers({
  initial,
  draft,
  onChange,
}: {
  initial: unknown;
  draft?: Record<string, string[]>;
  onChange: (path: string) => void;
}) {
  const [rows, setRows] = useState(() =>
    (
      draft?.headerName?.map((name, i): [string, string] => [name, draft.headerValue?.[i] ?? '']) ??
      Object.entries((initial ?? {}) as Record<string, string>)
    ).map(([name, value], id) => ({
      name,
      value,
      id,
    })),
  );
  const next = useRef(rows.length);
  return (
    <div>
      <h3>{labels.headers}</h3>
      <p>Передавайте учётные данные через секретные поля.</p>
      {rows.map(({ name, value, id }, i) => (
        <div
          key={id}
          className={styles.row}
          onChange={(event) => {
            event.stopPropagation();
            onChange('headers.' + name.trim());
          }}
        >
          <label>
            Имя заголовка {i + 1}
            <input
              name="headerName"
              required
              value={name}
              onChange={(event) => {
                const nextName = event.target.value;
                setRows(rows.map((row) => (row.id === id ? { ...row, name: nextName } : row)));
              }}
            />
          </label>
          <label>
            Значение заголовка {i + 1}
            <input name="headerValue" defaultValue={value} />
          </label>
          <button
            type="button"
            aria-label={'Удалить заголовок ' + (i + 1)}
            onClick={() => {
              setRows(rows.filter((r) => r.id !== id));
              onChange('headers.' + name.trim());
            }}
          >
            Удалить
          </button>
        </div>
      ))}
      <button
        type="button"
        name="addHeader"
        onClick={() => {
          setRows([...rows, { name: '', value: '', id: next.current++ }]);
          onChange('headers');
        }}
      >
        Добавить заголовок
      </button>
    </div>
  );
}

const pgKeys = ['host', 'port', 'database', 'sslmode', 'user', 'password'] as const;

function credentialSummary(c: Connection) {
  if (c.kind === 'postgres')
    return c.postgres
      ? [
          c.postgres.host,
          c.postgres.port,
          c.postgres.database,
          c.postgres.user,
          c.postgres.sslmode,
          c.postgres.has_password ? 'Пароль задан' : 'Без пароля',
        ].join(' · ')
      : 'Сохранённые реквизиты';
  const { auth, user, auth_header } = c.properties;
  return [
    auth || 'Без авторизации',
    user,
    auth_header,
    c.http_credential?.name ?? (c.http_credential ? 'Общая авторизация' : ''),
    c.secrets.token || c.secrets.password ? 'Секрет задан' : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

function credentialDraft(form: HTMLFormElement, kind: ConnectionKind) {
  const data = new FormData(form);
  if (kind === 'http' && !data.get('auth')) return 'Без авторизации';
  function selected(name: string) {
    const input = form.elements.namedItem(name);
    return input instanceof HTMLSelectElement ? input.selectedOptions[0]?.text : undefined;
  }
  const fields =
    kind === 'postgres'
      ? ['host', 'port', 'database', 'user', 'sslmode']
      : ['auth', 'user', 'auth_header', 'http_credential.name'];
  return [
    'Мой ввод',
    ...fields.map((k) => data.get(k)),
    selected('http_credential'),
    selected('http_credential.id'),
    data.get('password') || data.get('token') ? 'Новый секрет' : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

export function ConnectionForm({
  reportOnly,
  connection,
  review,
  onTransfer,
  dictionaries,
  onSubmit,
  busy,
  fields,
  onChange,
  savedCheck,
  onAttempt,
  disableCheck,
  disableSave,
}: Props) {
  const [generations, setGenerations] = useState<Record<string, number>>({});
  const [differences, setDifferences] = useState<RevisionField[]>();
  const [edit, setEdit] = useState(0);
  const [kind, setKind] = useState<ConnectionKind>(connection?.kind ?? 'postgres');
  const [drafts, setDrafts] = useState<Partial<Record<ConnectionKind, Record<string, string[]>>>>(
    {},
  );
  const [attempt, setAttempt] = useState(false);
  const group = kind === 'postgres' ? 'dsn' : kind === 'http' ? 'auth' : undefined;
  function groupChanged(form: HTMLFormElement) {
    return kind === 'postgres'
      ? postgresChanged(form)
      : kind === 'http' && httpAuthChanged(form, connection);
  }
  function changeKind(next: ConnectionKind) {
    const form = formRef.current!;
    const entries: Record<string, string[]> = {};
    let changed = false;
    for (const el of Array.from(form.elements)) {
      if (
        !(el instanceof HTMLInputElement || el instanceof HTMLSelectElement) ||
        !el.name ||
        ['name', 'kind'].includes(el.name)
      )
        continue;
      if (el.type === 'password') {
        if (
          el.value &&
          !window.confirm('При смене вида введённые секреты будут удалены. Продолжить?')
        )
          return;
        continue;
      }
      if (
        el instanceof HTMLInputElement
          ? el.value !== el.defaultValue || el.name === 'headerName'
          : el.value !== el.options[0]?.value
      )
        changed = true;
      (entries[el.name] ??= []).push(el.value);
    }
    setDrafts({ ...drafts, [kind]: changed ? entries : undefined });
    setKind(next);
  }
  const draft = drafts[kind];
  useLayoutEffect(() => {
    if (!draft) return;
    const form = formRef.current!;
    for (const [name, values] of Object.entries(draft)) {
      if (name === 'headerName' || name === 'headerValue') continue;
      const input = form.elements.namedItem(name);
      if (input instanceof HTMLInputElement || input instanceof HTMLSelectElement)
        input.value = values[0] ?? '';
    }
  }, [kind, draft]);

  const [error, setError] = useState<{ path: string; message: string }>();
  useEffect(() => {
    setError(undefined);
  }, [savedCheck]);
  const controls = connectionFields(
    dictionaries.connection_schemas?.[kind],
    connection?.properties ?? {},
    connection?.secrets,
  );
  const ordinary = controls?.filter(({ path }) =>
    kind === 'http' ? ['base_url', 'headers', 'timeout'].includes(path) : path !== 'dsn',
  );
  ordinary?.sort((a, b) => fieldOrder.indexOf(a.path) - fieldOrder.indexOf(b.path));
  const secrets: Record<string, boolean> = connection?.secrets ?? {};
  const grafana = dictionaries.connections
    .filter((c) => c.kind === 'grafana' && c.scope !== 'report')
    .map((c) => c.name);
  const formRef = useRef<HTMLFormElement>(null);
  function values(
    form: HTMLFormElement,
    { path, type, secret, value }: NonNullable<typeof controls>[number],
  ) {
    if (type === 'object') {
      const names = form.querySelectorAll<HTMLInputElement>('[name=headerName]');
      const values = form.querySelectorAll<HTMLInputElement>('[name=headerValue]');
      return {
        before: JSON.stringify(Object.entries(connection?.properties.headers ?? {})),
        local: JSON.stringify(Array.from(names, (name, i) => [name.value, values[i]?.value])),
      };
    }
    const action = secret && secrets[path];
    const input = form.elements.namedItem(action ? 'action.' + path : path);
    if (!(input instanceof HTMLInputElement || input instanceof HTMLSelectElement))
      return { before: value, local: value };
    if (action) {
      const before = secrets[path] ? 'Задано' : 'Не задано';
      return {
        before,
        clear: input.value === 'clear',
        local:
          input.value === 'replace' ? 'Заменить' : input.value === 'clear' ? 'Очистить' : before,
      };
    }
    if (secret) return { before: 'Не задано', local: input.value ? 'Заменить' : 'Не задано' };
    return { before: value, local: input.validity.badInput ? 'Незавершённое число' : input.value };
  }
  const refreshDirty = useUnsavedForm(formRef, 'подключения', (form) => {
    if (
      groupChanged(form) ||
      Object.entries(drafts).some(([type, values]) => type !== kind && values)
    )
      return true;
    if (kind !== (connection?.kind ?? 'postgres')) return true;
    if (!connection && form.querySelector<HTMLInputElement>('[name=name]')?.value) return true;
    return (
      ordinary?.some((field) => {
        const { before, local } = values(form, field);
        return before !== local;
      }) ?? false
    );
  });
  useLayoutEffect(() => {
    const form = formRef.current;
    if (!connection || !review || !form || !controls) {
      setDifferences(undefined);
      return;
    }
    const fresh = review.connection;
    const latest = connectionFields(
      dictionaries.connection_schemas?.[kind],
      fresh.properties,
      fresh.secrets,
    );
    if (!latest || fresh.kind !== kind) {
      setDifferences(undefined);
      return;
    }
    const rows: RevisionField[] = [];
    const stored: Record<string, boolean> = fresh.secrets;
    if (group === 'dsn' && connection.postgres && fresh.postgres) {
      const values = new FormData(form);
      for (const key of pgKeys) {
        const secret = key === 'password';
        const before = secret
          ? connection.postgres.has_password
            ? 'Задано'
            : 'Не задано'
          : String(connection.postgres[key]);
        const server = secret
          ? fresh.postgres.has_password
            ? 'Задано'
            : 'Не задано'
          : String(fresh.postgres[key]);
        const local = secret
          ? values.get(key)
            ? 'Заменить'
            : before
          : String(values.get(key) ?? '');
        if (before !== local || before !== server)
          rows.push({ key, label: labels[key]!, before, local, server, requireChoice: secret });
      }
    } else if (group) {
      const before = credentialSummary(connection);
      const server = credentialSummary(fresh);
      const local = groupChanged(form) ? credentialDraft(form, kind) : before;
      if (local !== before || before !== server)
        rows.push({
          key: group,
          label: labels[group]!,
          before,
          local,
          server,
          requireChoice: true,
        });
    }
    for (const field of ordinary ?? []) {
      const { path, type, secret } = field;
      const { before, local, clear } = values(form, field);
      let server = latest.find((candidate) => candidate.path === path)!.value;
      if (secret) server = stored[path] ? 'Задано' : 'Не задано';
      if (type === 'object')
        server = JSON.stringify(Object.entries(fresh.properties.headers ?? {}));
      if (before !== local || before !== server)
        rows.push({
          key: path,
          label: labels[path] ?? path,
          before,
          local,
          server,
          requireChoice: secret,
          sameAsServer: clear && !stored[path],
        });
    }
    setDifferences(rows);
  }, [review, connection, dictionaries, edit, kind]);

  function transfer(selected: Set<string>) {
    if (!review || !controls) return;
    // Оставляем выбранные поля в DOM, включая ввод секретов. Остальные открываем заново.
    const next = { ...generations };
    for (const { path } of controls) if (!selected.has(path)) next[path] = (next[path] ?? 0) + 1;
    if (connection?.postgres && review.connection.postgres) {
      next.dsn = generations.dsn ?? 0;
      for (const key of pgKeys) if (!selected.has(key)) next[key] = (next[key] ?? 0) + 1;
    }
    setGenerations(next);

    setError(undefined);
    onTransfer?.();
  }

  const invalid = fields.map((f) =>
    (f.path || f.field || '')
      .replace(/^\//, '')
      .replace(/^(properties|secrets)[./]/, '')
      .replaceAll('/', '.')
      .replaceAll('~1', '/')
      .replaceAll('~0', '~'),
  );
  function refresh() {
    refreshDirty();
    if (review) setEdit((n) => n + 1);
  }
  function changed(path: string) {
    refresh();
    setAttempt(false);
    function affected(key?: string) {
      if (path === 'kind') return key !== 'name';
      return key === path || (key === 'headers' && path.startsWith('headers.'));
    }
    if (group || affected(error?.path)) setError(undefined);
    onChange(fields.filter((_, index) => !affected(invalid[index])));
  }
  function focus(path: string, headerIndex?: number) {
    const form = formRef.current;
    if (!form) return;
    if (path === 'headers' || path.startsWith('headers.')) {
      const inputs = Array.from(form.querySelectorAll<HTMLInputElement>('[name=headerName]'));
      const key = path.slice('headers.'.length);
      const target =
        (headerIndex === undefined
          ? inputs.find((input) => input.value.trim() === key)
          : inputs[headerIndex]) ??
        inputs[0] ??
        form.elements.namedItem('addHeader');
      if (target instanceof HTMLElement) target.focus();
      return;
    }
    const target =
      form.elements.namedItem(path) ??
      form.elements.namedItem('action.' + path) ??
      (kind === 'http' ? form.elements.namedItem('http_credential') : null);
    if (target instanceof HTMLElement) target.focus();
  }
  useEffect(() => {
    if (!busy && invalid[0]) focus(invalid[0]);
  }, [busy]);
  function issue(path: string) {
    if (error?.path === path)
      return (
        <p role="alert">
          {attempt && 'Проверка ввода · '}
          {error.message}
        </p>
      );
    const index = invalid.findIndex(
      (key) => key === path || (path === 'headers' && key.startsWith('headers.')),
    );
    const field = fields[index];
    if (!field) return null;
    let message = field.message ?? 'Проверьте значение и повторите проверку.';
    if (field.code === 'invalid' || field.code === 'invalid_schema') {
      if (urlFields.includes(path)) message = urlHint;
      if (path === 'headers')
        message = 'Проверьте имя и значение заголовка. Для авторизации используйте секретное поле.';
    }
    return <p role="alert">{message}</p>;
  }
  function control({
    path,
    type,
    value,
    secret,
    required = false,
  }: NonNullable<typeof controls>[number]) {
    const label = labels[path] ?? path;
    if (secret)
      return (
        <ConnectionSecret
          path={path}
          label={label}
          required={required}
          stored={connection ? !!secrets[path] : undefined}
        />
      );
    if (type === 'object')
      return <Headers draft={draft} initial={connection?.properties.headers} onChange={changed} />;
    const props = { name: path, defaultValue: value, required };
    let options: Record<string, string> | undefined;
    if (type === 'boolean') options = { '': 'По умолчанию (да)', true: 'Да', false: 'Нет' };

    if (path === 'grafana')
      options = { '': 'Без Grafana', ...Object.fromEntries(grafana.map((name) => [name, name])) };
    return (
      <label>
        {label}
        {required ? ' *' : ''}
        {options ? (
          <select {...props}>
            {value && !Object.hasOwn(options, value) && (
              <option value={value}>{value} (недоступно)</option>
            )}
            {Object.entries(options).map(([id, title]) => (
              <option key={id} value={id}>
                {title}
              </option>
            ))}
          </select>
        ) : (
          <input
            {...props}
            type={type === 'integer' && !duration(path) ? 'number' : 'text'}
            inputMode={duration(path) ? 'decimal' : undefined}
            placeholder={
              kind === 'prometheus' && path === 'timeout' ? 'Grafana или 30 с' : defaults[path]
            }
            // Для одного минуса value остаётся пустым, и React не вызывает onChange.
            onInput={type === 'integer' ? refresh : undefined}
          />
        )}
      </label>
    );
  }
  function additional(path: string) {
    return duration(path) || ['read_only', 'max_conns', 'headers'].includes(path);
  }
  function renderField(field: NonNullable<typeof controls>[number]) {
    return (
      <div key={field.path + ':' + (generations[field.path] ?? 0)}>
        {control(field)}
        {duration(field.path) && (
          <p>
            Пусто или 0 —{' '}
            {kind === 'prometheus'
              ? 'тайм-аут Grafana при доступе через неё, иначе 30 с'
              : field.path === 'Timeout'
                ? 'без ограничения клиента'
                : '30 с'}
            . {kind === 'http' && 'Значение узла имеет приоритет.'}
          </p>
        )}
        {issue(field.path)}
      </div>
    );
  }
  const form = (
    <form
      ref={formRef}
      className={styles.form}
      method="post"
      noValidate
      autoComplete="off"
      onChange={(event) => {
        const input = event.target;
        if (input instanceof HTMLInputElement || input instanceof HTMLSelectElement)
          changed(input.name.replace(/^action\./, ''));
      }}
      onSubmit={(event) => {
        event.preventDefault();
        const test =
          (event.nativeEvent as SubmitEvent).submitter?.getAttribute('value') === 'check';
        if (!ordinary || busy || (test ? disableCheck : disableSave)) return;
        onAttempt();
        setAttempt(test);
        setError(undefined);
        const form = event.currentTarget;
        const data = new FormData(form);
        const result = connectionInput(
          kind,
          connection?.name ?? String(data.get('name') ?? ''),
          ordinary,
          data,
          connection?.secrets,
          test,
        );
        if (result.error) {
          setError(result.error);
          focus(result.error.path, result.error.headerIndex);
          return;
        }
        if (kind === 'postgres') {
          const pg = postgresInput(data, connection, test);
          if ('error' in pg) {
            setError(pg.error);
            focus(pg.error.path);
            return;
          }
          Object.assign(result.body, pg);
        }
        if (kind === 'http') {
          const auth = httpAuth(data, connection, test);
          if (auth.error) {
            setError(auth.error);
            focus(auth.error.path);
            return;
          }
          Object.assign(result.body.properties, auth.body.properties);
          result.body.secrets = auth.body.secrets;
          result.body.http_credential = auth.body.http_credential;
        }
        if (connection && !test && !result.body.http_credential) {
          const changedDestination = ordinary.some((field) => {
            if (field.secret || !destination.has(field.path)) return false;
            const { before, local } = values(form, field);
            return before !== local;
          });
          const kept = Object.keys(secrets).find(
            (key) => secrets[key] && !Object.hasOwn(result.body.secrets ?? {}, key),
          );
          if (changedDestination && kept) {
            setError({
              path: kept,
              message:
                'Назначение изменилось. Замените секрет или очистите его, если это разрешено.',
            });
            focus(kept);
            return;
          }
        }
        onSubmit(result.body, test);
      }}
    >
      <fieldset disabled={busy}>
        {ordinary && (
          <div className={styles.actions}>
            <button type="submit" className={styles.save} disabled={disableSave}>
              Сохранить
            </button>
            <button type="submit" value="check" disabled={disableCheck}>
              Проверить подключение
            </button>
          </div>
        )}
        {invalid.length > 0 && (
          <div role="alert" className={styles.actions}>
            Проверьте поля
            {invalid.map((key, i) => {
              const path = key.startsWith('headers.') ? 'headers' : key;
              return Object.hasOwn(labels, path) ? (
                <button key={i} type="button" onClick={() => focus(key)}>
                  {labels[path]}
                </button>
              ) : (
                <span key={i}>Ошибка в настройках подключения.</span>
              );
            })}
          </div>
        )}
        <div className={styles.row}>
          <div>
            <label>
              Имя *
              <input
                aria-label="Имя"
                name="name"
                required
                readOnly={!!connection}
                defaultValue={connection?.name}
              />
            </label>
            {issue('name')}
          </div>
          <div>
            <label>
              Вид
              <select
                name="kind"
                aria-label="Вид"
                value={kind}
                disabled={!!connection}
                onChange={(e) => {
                  changeKind(e.target.value as ConnectionKind);
                }}
              >
                {Object.entries(kindNames).map(([id, title]) => (
                  <option key={id} value={id}>
                    {title}
                  </option>
                ))}
              </select>
            </label>
            {issue('kind')}
          </div>
        </div>
        {!ordinary ? (
          <p role="alert">Схема подключения недоступна или несовместима. Обновите страницу.</p>
        ) : (
          <div key={kind} className={styles.fields}>
            {kind === 'prometheus' && (
              <p>Укажите прямой URL или выберите Grafana и задайте UID источника.</p>
            )}
            {ordinary.filter((f) => urlFields.includes(f.path)).map(renderField)}
            {group && (
              <div
                key={group + (generations[group] ?? 0)}
                data-postgres={kind === 'postgres' || undefined}
              >
                {kind === 'postgres' ? (
                  <Postgres connection={connection} generations={generations} />
                ) : (
                  <HttpAuth
                    reportOnly={reportOnly}
                    draft={draft}
                    connection={connection}
                    dictionaries={dictionaries}
                  />
                )}
                {[...new Set([...invalid, error?.path])].map((path) =>
                  path &&
                  !ordinary.some((f) => f.path === path) &&
                  !['name', 'kind'].includes(path) &&
                  !path.startsWith('headers.') ? (
                    <div key={path}>{issue(path)}</div>
                  ) : null,
                )}
              </div>
            )}
            {ordinary
              .filter((f) => !urlFields.includes(f.path) && !additional(f.path))
              .map(renderField)}
            {ordinary.some((f) => additional(f.path)) && (
              <>
                <h3>Дополнительные настройки</h3>
                {ordinary.filter((f) => additional(f.path)).map(renderField)}
              </>
            )}
          </div>
        )}
      </fieldset>
    </form>
  );
  return (
    <>
      {review && connection && (
        <div className={resource.conflict}>
          <h3>Сравните изменения</h3>
          <p>Было · Ревизия {connection.revision}</p>
          <p>На сервере · Ревизия {review.connection.revision}</p>
          {!differences ? (
            <p role="alert">Схема подключения недоступна или несовместима. Обновите страницу.</p>
          ) : differences.some((f) => f.before !== f.local) ? (
            <RevisionReview
              key={review.etag + ':' + edit}
              fields={differences}
              onApply={transfer}
              onDiscard={() => transfer(new Set())}
            />
          ) : (
            <button type="button" onClick={() => transfer(new Set())}>
              Принять актуальную версию
            </button>
          )}
        </div>
      )}
      {form}
    </>
  );
}
