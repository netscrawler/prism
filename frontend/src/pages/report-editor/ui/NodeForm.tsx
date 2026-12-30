import { Link } from 'react-router';
import { useMemo, useRef, useState } from 'react';
import {
  completePostgres,
  type EditorComponent,
  type EditorDictionaries,
} from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { inputCompletion } from '../model/inputCompletion';
import { context, fieldLists, type ReportValues } from '../model/components';
import type { GraphNode } from '../model/graph';
import type { Schema } from '../model/schema';
import { Code, type CodeExtras } from '../../../shared/ui/code-editor/Code';
import { Connection } from './Connection';
import { HttpOptions } from './HttpOptions';
import { SchemaFields } from './SchemaFields';
import { rounded } from './CastRules';
import { FieldList } from './FieldList';
import styles from './NodeForm.module.css';

type Props = {
  children?: React.ReactNode;
  headers?: Record<string, string>;
  columns?: Parameters<typeof context>[3];
  queryPreview?: CodeExtras;
  node: GraphNode;
  nodes: GraphNode[];
  report: ReportValues;
  component: EditorComponent;
  dictionaries: EditorDictionaries;
  readOnly: boolean;
  error?: { field: string; line: number; column: number };
  onChange: (changes: Record<string, unknown>, group?: string) => void;
};

export function NodeForm({
  children,
  headers,
  columns: inputColumns,
  queryPreview,
  node,
  nodes,
  report,
  component,
  dictionaries,
  readOnly,
  error,
  onChange,
}: Props) {
  const current = report.nodes![nodes.indexOf(node)]!;
  const properties = current.properties ?? {};
  const schema = component.properties_schema as Schema;
  const fields =
    fieldLists.has(node.component) || node.component === 'src.dataset'
      ? {}
      : { ...schema.properties };
  const [switchTo, setSwitchTo] = useState<'script' | 'script_name'>();
  const typing = useRef<string | undefined>(undefined);
  const name = node.component;
  const lua = name === 'xf.lua';
  const check = name === 'qa.assert';
  const library = lua && properties.script_name !== undefined;
  const scripts = library
    ? dictionaries.scripts.filter((name) => dictionaries.script_actions[name]?.use)
    : [];
  const selected = String(properties.script_name);
  const sql = name === 'xf.sql' || check;
  const postgres = name === 'src.postgres';
  const connection = postgres ? (current.connection ?? component.connection.default) : undefined;
  const complete = useMemo(() => {
    if (
      !connection ||
      !dictionaries.connections.some((c) => c.kind === 'postgres' && c.name === connection)
    )
      return;
    return async (query: string, cursor: number, signal: AbortSignal) =>
      (await completePostgres({ body: { query, cursor, connection }, headers, signal })).data;
  }, [connection, dictionaries.connections, headers]);
  const inputs = context(report, nodes, node, inputColumns);
  const { fields: columns, params, hints } = inputs;
  const single = component.outputs.count === 1;
  const code = postgres ? 'query' : lua ? 'script' : 'sql';
  if (lua) delete fields.script_name;
  if (lua || sql || postgres) delete fields[code];
  if (name === 'src.http') {
    delete fields.secret;
    delete fields.options;
    delete fields.card_uuid;
  }
  if (name === 'snk.report') delete fields.layout;
  function change(key: string, value: unknown) {
    if (name === 'xf.num.bucketize' && key === 'mode') {
      onChange(
        value === 'manual'
          ? { low: undefined, high: undefined, buckets: undefined, bounds: '' }
          : { bounds: undefined, labels: undefined },
      );
      return;
    }
    if (key === 'emit_seq' && !value) {
      onChange({ emit_seq: false, seq_column: undefined });
      return;
    }
    if (key === 'target_type' && !rounded(String(value))) {
      onChange({ target_type: value, rounding: undefined });
      return;
    }
    const input = document.activeElement;
    const editing =
      input instanceof HTMLTextAreaElement ||
      (input instanceof HTMLInputElement && ['text', 'url'].includes(input.type));
    if (editing) typing.current ??= crypto.randomUUID();
    onChange({ [key]: value }, editing ? typing.current : undefined);
  }
  function mode(next: 'script' | 'script_name') {
    const remove = next === 'script' ? 'script_name' : 'script';
    onChange({ [remove]: undefined, [next]: properties[next] ?? '' });
    setSwitchTo(undefined);
  }
  return (
    <section
      aria-label="Свойства компонента"
      className={styles.form}
      onBlur={() => {
        typing.current = undefined;
      }}
    >
      {fieldLists.has(name) && (
        <FieldList component={name} inputs={inputs} properties={properties} onChange={change} />
      )}
      {children}
      {component.kind === 'source' && name !== 'src.dataset' && (
        <Connection
          component={component}
          dictionaries={dictionaries}
          properties={properties}
          connection={current.connection}
          readOnly={readOnly}
          onChange={(changes) =>
            Object.keys(changes).length === 1 && 'card_uuid' in changes
              ? change('card_uuid', changes.card_uuid)
              : onChange(changes)
          }
        />
      )}
      <label>
        {single ? 'Выходная таблица' : 'Поле output (не создаёт таблицу)'}
        <input
          name="/output"
          value={current.output ?? ''}
          placeholder={single ? node.id : undefined}
          onChange={(e) => change('output', e.target.value || undefined)}
        />
      </label>
      {current.output !== undefined &&
        (!current.output ||
          Array.from(current.output).length > 128 ||
          /[\p{Cc}]/u.test(current.output)) && (
          <p className={styles.error}>Укажите от 1 до 128 символов без управляющих знаков.</p>
        )}
      {(sql || lua) && (
        <div className={styles.help}>
          {columns.length > 0 && (
            <p>
              Поля · <code>{columns.join(', ')}</code>
            </p>
          )}
          <code>{lua ? 'params' : '_params'}</code> · {params.join(', ') || 'Нет параметров'}
        </div>
      )}
      {check && (
        <p>
          Верните одну строку с логическим ok и необязательным message. При ok = false действие fail
          остановит выполнение, warn оставит предупреждение.
        </p>
      )}
      {lua && (
        <>
          <label>
            Скрипт Lua *
            <select
              aria-label="Режим Lua"
              value={library ? 'script_name' : 'script'}
              onChange={(e) => {
                const next = e.target.value === 'script' ? 'script' : 'script_name';
                if (properties[library ? 'script_name' : 'script']) setSwitchTo(next);
                else mode(next);
              }}
            >
              <option value="script">Встроенный</option>
              <option value="script_name">Из библиотеки</option>
            </select>
          </label>
          <Link to="/scripts">Библиотека Lua</Link>
          {properties.script_name !== undefined && properties.script !== undefined && (
            <p className={styles.error}>
              Заданы оба варианта. Выберите встроенный скрипт или исправьте JSON.
            </p>
          )}
          {library && (
            <label>
              Скрипт библиотеки
              <select
                required
                aria-label="Скрипт библиотеки"
                name="/properties/script_name"
                value={selected}
                onChange={(e) => change('script_name', e.target.value)}
              >
                <option value="">Выберите скрипт…</option>
                {!!properties.script_name && !scripts.includes(selected) && (
                  <option disabled value={selected}>
                    Недоступен · {selected}
                  </option>
                )}
                {scripts.map((script) => (
                  <option key={script}>{script}</option>
                ))}
              </select>
            </label>
          )}
          {library &&
            scripts.includes(selected) &&
            !dictionaries.script_actions[selected]?.view && (
              <p>Можно использовать без просмотра кода.</p>
            )}
          {switchTo && (
            <Confirm
              title="Переключить режим Lua?"
              action="Переключить"
              onConfirm={() => mode(switchTo)}
              onCancel={() => setSwitchTo(undefined)}
            >
              <p>
                Узел «{node.id}» потеряет{' '}
                {switchTo === 'script'
                  ? 'ссылку на библиотеку (script_name)'
                  : 'встроенный код (script)'}
                . Объявленные таблицы сохранятся.
              </p>
            </Confirm>
          )}
        </>
      )}
      {(sql || postgres || (lua && !library)) && (
        <Code
          complete={complete}
          local={
            lua || name === 'xf.sql'
              ? {
                  key: JSON.stringify([node.id, hints]),
                  suggest: (text, cursor) =>
                    inputCompletion(lua ? 'lua' : 'sql', inputs, text, cursor),
                }
              : undefined
          }
          extras={queryPreview}
          trial={lua && !readOnly ? 'draft' : undefined}
          language={lua ? 'lua' : 'sql'}
          label={lua ? 'Lua' : 'SQL'}
          value={String(properties[code] ?? '')}
          onChange={(value) => change(code, value)}
          hints={postgres ? [] : hints}
          readOnly={readOnly}
          name={'/properties/' + code}
          error={error?.field === '/properties/' + code ? error : undefined}
        />
      )}
      {lua && (
        <p className={styles.help}>Для привязки к макету объявите выходные таблицы и их столбцы.</p>
      )}
      <SchemaFields
        cel={
          component.kind === 'source'
            ? {
                hints: ['period_from', 'period_to', 'params', ...params.map((p) => 'params.' + p)],
                readOnly,
                error,
              }
            : undefined
        }
        fields={fields}
        required={schema.required ?? []}
        value={properties}
        onChange={change}
      />
      {name === 'src.http' && schema.properties?.options && (
        <HttpOptions
          schema={schema.properties.options}
          value={(properties.options ?? {}) as Record<string, unknown>}
          onChange={(next) => change('options', next)}
        />
      )}
      {name === 'snk.report' && (
        <p className={styles.help}>Расположение блоков меняется на вкладке «Макет».</p>
      )}
    </section>
  );
}
