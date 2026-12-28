import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useId } from 'react';
import { flushSync } from 'react-dom';
import type { context } from '../model/components';
import { NewColumn } from './NewColumn';
import { CastRules } from './CastRules';
import { RenamePairs } from './RenamePairs';
import { orderActions, removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/fields';

type Props = {
  component: string;
  inputs: ReturnType<typeof context>;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

export function FieldList({ component, inputs, properties, onChange }: Props) {
  const tables = useId();
  const columns = useId();
  const table = String(properties.table ?? '');
  const known = inputs.fieldsByTable.get(table) ?? [];

  let Fields = Names;
  if (component === 'xf.compare') Fields = Compare;
  if (component === 'xf.cast') Fields = CastRules;
  if (component === 'xf.rename') Fields = RenamePairs;

  return (
    <>
      <label>
        Входная таблица
        <input
          required
          name="/properties/table"
          list={tables}
          value={table}
          onChange={(e) => onChange('table', e.target.value)}
        />
      </label>
      <datalist id={tables}>
        {inputs.tables.map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      <datalist id={columns}>
        {Array.from(new Set(known)).map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      {component === 'xf.addcol' || component === 'xf.coalesce' ? (
        <NewColumn
          coalesce={component === 'xf.coalesce'}
          columns={columns}
          properties={properties}
          onChange={onChange}
        />
      ) : (
        <Fields columns={columns} properties={properties} onChange={onChange} />
      )}
    </>
  );
}

const comparisons = {
  eq: '= Равно',
  neq: '≠ Не равно',
  lt: '< Меньше',
  le: '≤ Меньше или равно',
  gt: '> Больше',
  ge: '≥ Больше или равно',
};

function Compare({
  columns,
  properties,
  onChange,
}: Pick<Props, 'properties' | 'onChange'> & { columns: string }) {
  const op = String(properties.op ?? 'eq');
  function field(key: 'left' | 'right' | 'column', label: string) {
    return (
      <label>
        {label}
        <input
          required
          name={'/properties/' + key}
          list={key === 'column' ? undefined : columns}
          value={String(properties[key] ?? '')}
          onChange={(e) => onChange(key, e.target.value)}
        />
      </label>
    );
  }
  return (
    <>
      {field('left', 'Левое поле')}
      <label>
        Сравнение
        <select name="/properties/op" value={op} onChange={(e) => onChange('op', e.target.value)}>
          {!Object.hasOwn(comparisons, op) && (
            <option disabled value={op}>
              {op} · недоступно
            </option>
          )}
          {Object.entries(comparisons).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      </label>
      {field('right', 'Правое поле')}
      {field('column', 'Новое поле')}
    </>
  );
}

function Names({
  columns,
  properties,
  onChange,
}: Pick<Props, 'properties' | 'onChange'> & { columns: string }) {
  const fields = (properties.fields ?? []) as string[];
  function add() {
    flushSync(() => onChange('fields', [...fields, '']));
    document.getElementById(columns + '-' + fields.length)?.focus();
  }

  return (
    <>
      <h3>Поля</h3>
      {fields.map((field, index) => {
        const label = 'поле ' + (index + 1);
        const order = orderActions(path, index, fields.length, (delta) => {
          const next = fields.slice();
          next.splice(index, 1);
          next.splice(index + delta, 0, field);
          onChange('fields', next);
        });
        return (
          <div className={styles.field} key={index} data-error-anchor>
            <input
              id={columns + '-' + index}
              name={path + '/' + index}
              required
              aria-label={'Поле ' + (index + 1)}
              list={columns}
              value={field}
              onChange={(e) =>
                onChange(
                  'fields',
                  fields.map((item, i) => (i === index ? e.target.value : item)),
                )
              }
            />
            <button aria-label={'Переместить ' + label + ' вверх'} {...order.up}>
              <ArrowUp size={14} />
            </button>
            <button aria-label={'Переместить ' + label + ' вниз'} {...order.down}>
              <ArrowDown size={14} />
            </button>
            <button
              aria-label={'Удалить ' + label}
              {...removeAction(path, index, fields.length, () =>
                onChange(
                  'fields',
                  fields.filter((_, i) => i !== index),
                ),
              )}
            >
              <Trash2 size={14} />
            </button>
          </div>
        );
      })}
      {new Set(fields).size !== fields.length && (
        <p className={styles.error}>Укажите каждое поле один раз.</p>
      )}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} />
        Добавить поле
      </button>
    </>
  );
}
