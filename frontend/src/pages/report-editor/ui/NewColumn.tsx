import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { flushSync } from 'react-dom';
import { responses, rounded, roundingOptions, targetOptions } from './CastRules';
import { orderActions, removeAction } from './listActions';
import styles from './SchemaFields.module.css';

type Expression =
  | { column: string }
  | { type: string; value: string }
  | { op: string; left: Expression; right: Expression };
type Props = {
  coalesce: boolean;
  columns: string;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};
const path = '/properties/values';

function size(value: Expression): number {
  return value && 'op' in value ? 1 + size(value.left) + size(value.right) : 1;
}

export function NewColumn({ coalesce, columns, properties, onChange }: Props) {
  const target = String(properties.target_type ?? '');
  const expression = (properties.expression ?? { column: '' }) as Expression;
  const values = (properties.values ?? []) as Expression[];
  function add() {
    flushSync(() => onChange('values', [...values, { column: '' }]));
    document.getElementById(columns + '-' + values.length)?.focus();
  }
  return (
    <>
      <label>
        Новое поле
        <input
          required
          name="/properties/column"
          value={String(properties.column ?? '')}
          onChange={(e) => onChange('column', e.target.value)}
        />
      </label>
      <label>
        Тип результата
        <select
          required
          name="/properties/target_type"
          value={target}
          onChange={(e) => onChange('target_type', e.target.value)}
        >
          <option value="">Выберите тип…</option>
          {targetOptions}
        </select>
      </label>
      {rounded(target) && (
        <label>
          Округление{target === 'decimal' && ' до 4 знаков'}
          <select
            name="/properties/rounding"
            value={String(properties.rounding ?? 'half_away')}
            onChange={(e) => onChange('rounding', e.target.value)}
          >
            {roundingOptions}
          </select>
        </label>
      )}
      <label>
        При ошибке
        <select
          name="/properties/on_error"
          value={String(properties.on_error ?? 'null')}
          onChange={(e) => onChange('on_error', e.target.value)}
        >
          {responses}
        </select>
      </label>
      {!coalesce ? (
        <Operand
          columns={columns}
          value={expression}
          base="/properties/expression"
          number=""
          canGrow={size(expression) < 63}
          change={(next) => onChange('expression', next)}
        />
      ) : (
        <>
          <h3>Первое значение, отличное от NULL</h3>
          {values.map((value, i) => {
            const number = String(i + 1);
            const order = orderActions(path, i, values.length, (delta) => {
              const next = values.slice();
              next.splice(i, 1);
              next.splice(i + delta, 0, value);
              onChange('values', next);
            });
            return (
              <div key={i} className={styles.item}>
                <div className={styles.row}>
                  <strong>Значение {number}</strong>
                  <button aria-label={'Переместить значение ' + number + ' вверх'} {...order.up}>
                    <ArrowUp size={14} />
                  </button>
                  <button aria-label={'Переместить значение ' + number + ' вниз'} {...order.down}>
                    <ArrowDown size={14} />
                  </button>
                  <button
                    aria-label={'Удалить значение ' + number}
                    {...removeAction(path, i, values.length, () =>
                      onChange(
                        'values',
                        values.filter((_, index) => index !== i),
                      ),
                    )}
                  >
                    <Trash2 size={14} />
                  </button>
                </div>
                <Operand
                  columns={columns}
                  id={columns + '-' + i}
                  value={value}
                  base={path + '/' + i}
                  number={number}
                  change={(next) =>
                    onChange(
                      'values',
                      values.map((item, index) => (index === i ? next : item)),
                    )
                  }
                />
              </div>
            );
          })}
          <button id={'add-' + path} data-field={path} disabled={values.length >= 32} onClick={add}>
            <Plus size={14} /> Добавить значение
          </button>
        </>
      )}
    </>
  );
}

type OperandProps = {
  columns: string;
  id?: string;
  base: string;
  number: string;
  value: Expression;
  canGrow?: boolean;
  change: (next: Expression) => void;
};

function Operand({
  columns,
  id,
  base,
  number,
  value = { column: '' },
  canGrow,
  change,
}: OperandProps) {
  const suffix = number ? ' ' + number : '';
  const operation = 'op' in value;
  const kind = operation ? value.op : 'type' in value ? 'constant' : 'column';
  function select(next: string) {
    if (next === 'column') change({ column: '' });
    else if (next === 'constant') change({ type: 'string', value: '' });
    else
      change(operation ? { ...value, op: next } : { op: next, left: value, right: { column: '' } });
  }
  return (
    <div className={styles.group}>
      <label>
        {canGrow === undefined ? 'Источник' : 'Выражение' + suffix}
        <select
          id={id}
          aria-label={canGrow === undefined ? 'Источник' + suffix : 'Выражение' + suffix}
          data-field={base}
          name={base + '/op'}
          value={kind}
          onChange={(e) => select(e.target.value)}
        >
          <option value="column">Поле</option>
          <option value="constant">Константа</option>
          {(operation || (canGrow && number.split('.').length < 8)) && (
            <>
              <option value="add">+ Сложить</option>
              <option value="sub">− Вычесть</option>
              <option value="mul">× Умножить</option>
              <option value="div">÷ Разделить</option>
              <option value="concat">Объединить строки</option>
            </>
          )}
        </select>
      </label>
      {operation ? (
        <div className={styles.item}>
          {(['left', 'right'] as const).map((side, i) => (
            <Operand
              key={side}
              columns={columns}
              base={base + '/' + side}
              number={(number ? number + '.' : '') + (i + 1)}
              value={value[side]}
              canGrow={canGrow}
              change={(next) => change({ ...value, [side]: next })}
            />
          ))}
        </div>
      ) : 'type' in value ? (
        <>
          <label>
            Тип константы{suffix}
            <select
              name={base + '/type'}
              value={value.type}
              onChange={(e) => change({ ...value, type: e.target.value })}
            >
              {targetOptions}
            </select>
          </label>
          <label>
            Константа{suffix}
            <textarea
              rows={1}
              name={base + '/value'}
              value={value.value ?? ''}
              onChange={(e) => change({ ...value, value: e.target.value })}
            />
          </label>
        </>
      ) : (
        <label>
          Поле{suffix}
          <input
            required
            list={columns}
            name={base + '/column'}
            value={value.column ?? ''}
            onChange={(e) => change({ column: e.target.value })}
          />
        </label>
      )}
    </div>
  );
}
