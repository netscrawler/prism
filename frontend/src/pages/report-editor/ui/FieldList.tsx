import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useId } from 'react';
import { flushSync } from 'react-dom';
import type { context } from '../model/components';
import { orderActions, removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/fields';

type Props = {
  inputs: ReturnType<typeof context>;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

export function FieldList({ inputs, properties, onChange }: Props) {
  const tables = useId();
  const columns = useId();
  const table = String(properties.table ?? '');
  const fields = (properties.fields ?? []) as string[];
  const known = inputs.fieldsByTable.get(table) ?? [];

  function add() {
    flushSync(() => onChange('fields', [...fields, '']));
    document.getElementById(columns + '-' + fields.length)?.focus();
  }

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
      <h3>Поля</h3>
      <datalist id={columns}>
        {Array.from(new Set(known)).map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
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
