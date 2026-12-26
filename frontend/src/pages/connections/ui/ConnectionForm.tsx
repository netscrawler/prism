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
import {
  connectionFields,
  connectionInput,
  requiredField,
  urlFields,
  urlHint,
} from '../model/form';
import { kindNames } from '../model/kinds';
import { ConnectionSecret } from './ConnectionSecret';
import styles from '../../../shared/ui/ResourceForm.module.css';

type Props = {
  connection?: Connection;
  review?: { connection: Connection; etag: string };
  onTransfer: () => void;
  dictionaries: EditorDictionaries;
  onSubmit: (body: ConnectionInputWritable, test: boolean) => void;
  busy: boolean;
  fields: FieldError[];
  onChange: (remaining: FieldError[]) => void;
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
  dsn: 'Строка подключения (DSN)',
  read_only: 'Только чтение',
  max_conns: 'Соединения в пуле',
  statement_timeout: 'Ожидание запроса, нс',
  timeout: 'Таймаут, нс',
  Timeout: 'Таймаут, нс',
  headers: 'Открытые заголовки HTTP',
};

const destination = new Set([
  ...urlFields,
  'auth',
  'auth_header',
  'headers',
  'user',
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

function Headers({ initial, onChange }: { initial: unknown; onChange: (path: string) => void }) {
  const [rows, setRows] = useState(() =>
    Object.entries((initial ?? {}) as Record<string, string>).map(([name, value], id) => ({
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

export function ConnectionForm({
  connection,
  review,
  onTransfer,
  dictionaries,
  onSubmit,
  busy,
  fields,
  onChange,
  disableCheck,
  disableSave,
}: Props) {
  const [generations, setGenerations] = useState<Record<string, number>>({});
  const [differences, setDifferences] = useState<RevisionField[]>();
  const [edit, setEdit] = useState(0);
  const [kind, setKind] = useState<ConnectionKind>(connection?.kind ?? 'postgres');
  const [jiraHost, setJiraHost] = useState(String(connection?.properties.JiraHost ?? ''));
  const [error, setError] = useState<{ path: string; message: string }>();
  const controls = connectionFields(
    dictionaries.connection_schemas?.[kind],
    connection?.properties ?? {},
    connection?.secrets,
  );
  controls?.sort((a, b) => fieldOrder.indexOf(a.path) - fieldOrder.indexOf(b.path));
  const secrets: Record<string, boolean> = connection?.secrets ?? {};
  const grafana = dictionaries.connections.filter((c) => c.kind === 'grafana').map((c) => c.name);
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
    const action = secret && connection;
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
    return { before: value, local: input.validity.badInput ? 'Незавершённое число' : input.value };
  }
  const refreshDirty = useUnsavedForm(formRef, 'подключения', (form) => {
    if (kind !== (connection?.kind ?? 'postgres')) return true;
    if (!connection && form.querySelector<HTMLInputElement>('[name=name]')?.value) return true;
    return (
      controls?.some((field) => {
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
    for (const field of controls) {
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
    setGenerations(next);
    if (!selected.has('JiraHost')) setJiraHost(String(review.connection.properties.JiraHost ?? ''));
    setError(undefined);
    onTransfer();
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
    function affected(key?: string) {
      if (path === 'kind') return key !== 'name';
      return key === path || (key === 'headers' && path.startsWith('headers.'));
    }
    if (affected(error?.path)) setError(undefined);
    onChange(fields.filter((_, index) => !affected(invalid[index])));
  }
  function focus(path: string) {
    const form = formRef.current;
    if (!form) return;
    if (path === 'headers' || path.startsWith('headers.')) {
      const inputs = Array.from(form.querySelectorAll<HTMLInputElement>('[name=headerName]'));
      const key = path.slice('headers.'.length);
      const target =
        inputs.find((input) => input.value.trim() === key) ??
        inputs[0] ??
        form.elements.namedItem('addHeader');
      if (target instanceof HTMLElement) target.focus();
      return;
    }
    const target = form.elements.namedItem(path) ?? form.elements.namedItem('action.' + path);
    if (target instanceof HTMLElement) target.focus();
  }
  useEffect(() => {
    if (!busy && invalid[0]) focus(invalid[0]);
  }, [busy]);
  function issue(path: string) {
    if (error?.path === path) return <p role="alert">{error.message}</p>;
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
  function control({ path, type, value, secret }: NonNullable<typeof controls>[number]) {
    const required = requiredField(kind, path, jiraHost);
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
      return <Headers initial={connection?.properties.headers} onChange={changed} />;
    const props = { name: path, defaultValue: value, required };
    let options: Record<string, string> | undefined;
    if (type === 'boolean') options = { '': 'По умолчанию (да)', true: 'Да', false: 'Нет' };
    if (path === 'auth')
      options = { '': 'Без авторизации', basic: 'Basic', bearer: 'Bearer', header: 'Заголовок' };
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
            type={type === 'integer' ? 'number' : 'text'}
            placeholder={defaults[path]}
            // Для одного минуса value остаётся пустым, и React не вызывает onChange.
            onInput={type === 'integer' ? refresh : undefined}
            onChange={path === 'JiraHost' ? (e) => setJiraHost(e.target.value) : undefined}
          />
        )}
      </label>
    );
  }
  const form = (
    <form
      ref={formRef}
      className={styles.form}
      method="post"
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
        if (!controls || busy || (test ? disableCheck : disableSave)) return;
        const form = event.currentTarget;
        const data = new FormData(form);
        const result = connectionInput(
          kind,
          connection?.name ?? String(data.get('name') ?? ''),
          controls,
          data,
          connection?.secrets,
          test,
        );
        if (result.error) {
          setError(result.error);
          focus(result.error.path);
          return;
        }
        if (connection && !test) {
          const changedDestination = controls.some((field) => {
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
              Имя
              <input name="name" required readOnly={!!connection} defaultValue={connection?.name} />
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
                  setKind(e.target.value as ConnectionKind);
                  setJiraHost('');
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
        {!controls ? (
          <p role="alert">Схема подключения недоступна или несовместима. Обновите страницу.</p>
        ) : (
          <div key={kind} className={styles.fields}>
            {kind === 'prometheus' && (
              <p>Укажите прямой URL или выберите Grafana и задайте UID источника.</p>
            )}
            {controls.map((field) => (
              <div key={field.path + ':' + (generations[field.path] ?? 0)}>
                {control(field)}
                {issue(field.path)}
              </div>
            ))}
            <div className={styles.actions}>
              <button type="submit" className={styles.save} disabled={disableSave}>
                Сохранить
              </button>
              <button type="submit" value="check" disabled={disableCheck}>
                Проверить введённое
              </button>
            </div>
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
