import { useState } from 'react';
import { applicationRequest, sensitive } from '../model/library';
import type { ApplicationKind } from '../model/tabs';
import { execute, type Props } from './PrismTable';
import css from './Exploration.module.css';

const reportFields = [
  ['ids', 'ID приложений'],
  ['metrics', 'Метрики'],
  ['date1', 'Начало периода'],
  ['date2', 'Конец периода'],
] as const;

function text(value: unknown) {
  return typeof value === 'string' ? value : '';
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
  const table = report ? 'data' : text(settings.table);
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
  const { params, error } = parse(extra);
  function edit(patch: Record<string, unknown>) {
    change({ connection, table, params, ...patch });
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
      ) : (
        <label className={css.run}>
          {kind === 'jira' ? 'JQL' : 'UUID карточки'}
          <input
            required
            value={table}
            placeholder={kind === 'jira' ? 'project = SUPPORT' : 'UUID публичной карточки'}
            pattern={
              kind === 'metabase' ? '[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}' : undefined
            }
            onChange={(e) => edit({ table: e.target.value })}
          />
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
          placeholder="имя=значение, по одному на строку"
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
