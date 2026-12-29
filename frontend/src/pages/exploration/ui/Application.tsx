import { useState } from 'react';
import { applicationRequest, sensitive } from '../model/library';
import type { ApplicationKind } from '../model/tabs';
import { execute, type Props } from './PrismTable';
import css from './Exploration.module.css';

const queries = {
  jira: ['JQL', 'project = SUPPORT'],
  metabase: ['UUID карточки', 'UUID публичной карточки'],
  http: ['Путь GET', '/v1/orders'],
  prometheus: ['PromQL', 'up{job="${job}"}'],
  zabbix: ['Запрос Zabbix · JSON', '{"method":"problem.get","params":{"limit":"${n}"}}'],
} as const;

const reportFields = [
  ['ids', 'ID приложений'],
  ['metrics', 'Метрики'],
  ['date1', 'Начало периода'],
  ['date2', 'Конец периода'],
] as const;

function text(value: unknown) {
  return typeof value === 'string' ? value : '';
}

function parameterHint(kind: ApplicationKind, table: string) {
  if (kind === 'prometheus') return 'имя=значение · time или start, end и step';
  if (kind === 'grafana')
    return table === 'history'
      ? 'from, to, limit, alertname · имя=значение'
      : 'folder, group, state, alertname · имя=значение';
  return 'имя=значение, по одному на строку';
}

export function Application({
  kind,
  settings,
  change,
  busy,
  submit,
}: Props & { kind: ApplicationKind }) {
  const connection = text(settings.connection);
  const report = kind === 'appmetrica';
  const [query, setQuery] = useState(text(settings.table) || (kind === 'grafana' ? 'active' : ''));
  const table = report ? 'data' : query;
  const badPath = (value: string) =>
    kind === 'http' && /[?#%:;\t\\]|\/\/|(?:^|\/)\.{1,2}(?:\/|$)/.test(value);
  const fields = report ? reportFields : [];
  const saved = settings.params && typeof settings.params === 'object' ? settings.params : {};
  const [extra, setExtra] = useState(() => {
    const entries = Object.entries(saved).filter(
      ([name]) => !sensitive.test(name) && !fields.some(([key]) => key === name),
    );
    if (
      entries.some(
        ([key, value]) =>
          key.trim() !== key ||
          /[=\r\n]/.test(key) ||
          key.startsWith('{') ||
          /[\r\n]/.test(text(value)),
      )
    )
      return JSON.stringify(Object.fromEntries(entries), null, 2);
    return entries.map(([name, value]) => name + '=' + text(value)).join('\n');
  });
  function parse(input: string) {
    const values = new Map<string, string>(
      fields.map(([key]) => [key, text(Reflect.get(saved, key))]),
    );
    let error = '';
    function add(name: string, value: unknown) {
      if (!name.trim() || typeof value !== 'string')
        error = 'Укажите имя и строковое значение параметра.';
      else if (sensitive.test(name)) error = 'Реквизиты доступа задаются в подключении.';
      else if (values.has(name) || (kind === 'jira' && name.toLowerCase() === 'jql'))
        error = 'Параметр уже задан.';
      else values.set(name, value);
    }
    if (input.trimStart().startsWith('{')) {
      try {
        for (const [name, value] of Object.entries(JSON.parse(input))) add(name, value);
      } catch {
        error = 'Проверьте JSON параметров.';
      }
    } else {
      for (const line of input.split('\n')) {
        if (!line.trim()) continue;
        const i = line.indexOf('=');
        if (i < 1) error = 'Укажите параметры по одному на строку в формате имя=значение.';
        else add(line.slice(0, i).trim(), line.slice(i + 1));
      }
    }
    return { params: Object.fromEntries(values), error };
  }
  const { params, error: paramError } = parse(extra);
  const error = badPath(table)
    ? 'Укажите путь внутри подключения. Параметры GET вводите отдельно.'
    : paramError;
  function edit(patch: Record<string, unknown>) {
    change({ connection, table: badPath(table) ? '' : table, params, ...patch });
  }
  function changeQuery(value: string) {
    setQuery(value);
    if (kind === 'grafana' && (value === 'history' || table === 'history')) {
      setExtra('');
      edit({ table: value, params: {} });
    } else edit({ table: badPath(value) ? '' : value });
  }
  const valid =
    connection.trim() && table.trim() && fields.every(([key]) => params[key]?.trim()) && !error;
  return (
    <form
      className={css.fields}
      onSubmit={(event) => {
        event.preventDefault();
        if (valid && !busy) submit(applicationRequest(kind, connection, table, params));
      }}
    >
      <label>
        Подключение
        <input required value={connection} onChange={(e) => edit({ connection: e.target.value })} />
      </label>
      {report ? (
        <label>
          Отчёт
          <select>
            <option value="data">Таблица · data</option>
          </select>
        </label>
      ) : kind === 'grafana' ? (
        <label>
          Оповещения
          <select value={table} onChange={(e) => changeQuery(e.target.value)}>
            <option value="active">Активные</option>
            <option value="rules">Правила</option>
            <option value="history">История</option>
          </select>
        </label>
      ) : (
        <label className={css.run}>
          {queries[kind][0]}
          {kind === 'zabbix' || kind === 'prometheus' ? (
            <textarea
              required
              rows={2}
              value={table}
              placeholder={queries[kind][1]}
              onChange={(e) => changeQuery(e.target.value)}
            />
          ) : (
            <input
              required
              value={table}
              placeholder={queries[kind][1]}
              pattern={
                kind === 'metabase'
                  ? '[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}'
                  : undefined
              }
              onChange={(e) => changeQuery(e.target.value)}
            />
          )}
        </label>
      )}
      {fields.map(([name, label]) => (
        <label key={name}>
          {label}
          <input
            required
            type={name.startsWith('date') ? 'date' : 'text'}
            value={params[name]}
            min={name === 'date2' ? params.date1 : undefined}
            pattern={name === 'ids' ? '[1-9][0-9]*(,[1-9][0-9]*)*' : undefined}
            placeholder={name === 'ids' ? '123,456' : undefined}
            onChange={(e) => edit({ params: { ...params, [name]: e.target.value } })}
          />
        </label>
      ))}
      <label className={css.run}>
        Параметры
        <textarea
          rows={2}
          placeholder={parameterHint(kind, table)}
          value={extra}
          onChange={(e) => {
            setExtra(e.target.value);
            edit({ params: parse(e.target.value).params });
          }}
        />
      </label>
      {execute(busy || !valid)}
      {error && <p role="alert">{error}</p>}
    </form>
  );
}
