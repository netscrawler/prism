import { Plus, Trash2 } from 'lucide-react';
import { flushSync } from 'react-dom';
import { comparisons } from '../model/components';
import { removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/conditions';
const operators = {
  ...comparisons,
  between: 'В диапазоне включительно',
  in: 'В списке',
  not_in: 'Вне списка',
  like: 'По шаблону',
  not_like: 'Не по шаблону',
  starts_with: 'Начинается с',
  ends_with: 'Заканчивается на',
  contains: 'Содержит',
  is_null: 'Равно NULL',
  is_not_null: 'Не равно NULL',
};

function options(items: Record<string, string>, value: string) {
  return (
    <>
      {!Object.hasOwn(items, value) && (
        <option disabled value={value}>
          {value || 'Выберите'} · недоступно
        </option>
      )}
      {Object.entries(items).map(([key, title]) => (
        <option key={key} value={key}>
          {title}
        </option>
      ))}
    </>
  );
}

type Condition = { column: string; op: string; values?: string[] };
type Props = {
  columns: string;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

const list = (op: string) => op === 'in' || op === 'not_in';
function operands(op: string, values: string[] = []) {
  if (op === 'is_null' || op === 'is_not_null') return [];
  if (list(op) && values.length) return values;
  if (op === 'between') return [values[0] ?? '', values[1] ?? ''];
  return [values[0] ?? ''];
}

export function FilterConditions({ columns, properties, onChange }: Props) {
  const conditions = (properties.conditions ?? []) as Condition[];
  const mode = String(properties.mode ?? 'pass');
  const match = String(properties.match ?? 'all');
  function add() {
    flushSync(() =>
      onChange('conditions', [...conditions, { column: '', op: 'eq', values: [''] }]),
    );
    document.getElementById(path + '/' + conditions.length)?.focus();
  }
  return (
    <>
      <label>
        Оставить строки
        <select
          name="/properties/mode"
          value={mode}
          onChange={(e) => onChange('mode', e.target.value)}
        >
          {options({ pass: 'Подходящие', reject: 'Остальные' }, mode)}
        </select>
      </label>
      <label>
        Должны выполняться
        <select
          name="/properties/match"
          value={match}
          onChange={(e) => onChange('match', e.target.value)}
        >
          {options({ all: 'Все условия', any: 'Любое условие' }, match)}
        </select>
      </label>
      {conditions.map((condition, index) => {
        const base = path + '/' + index;
        const number = index + 1;
        const { op } = condition;
        const values = operands(op, condition.values);
        const valuePath = base + '/values';
        function update(change: Partial<Condition>) {
          onChange(
            'conditions',
            conditions.map((item, i) => (index === i ? { ...item, ...change } : item)),
          );
        }
        function addValue() {
          flushSync(() => update({ values: [...values, ''] }));
          document.getElementById(valuePath + '/' + values.length)?.focus();
        }
        return (
          <div key={index} className={styles.cast}>
            <label>
              Поле {number}
              <input
                required
                id={base}
                data-field={base}
                name={base + '/column'}
                list={columns}
                value={condition.column ?? ''}
                onChange={(e) => update({ column: e.target.value })}
              />
            </label>
            <button
              aria-label={'Удалить условие ' + number}
              {...removeAction(path, index, conditions.length, () =>
                onChange(
                  'conditions',
                  conditions.filter((_, i) => i !== index),
                ),
              )}
            >
              <Trash2 size={14} />
            </button>
            <label>
              Оператор {number}
              <select
                name={base + '/op'}
                data-field={values.length ? undefined : valuePath}
                value={op ?? ''}
                onChange={(e) =>
                  update({ op: e.target.value, values: operands(e.target.value, values) })
                }
              >
                {options(operators, op ?? '')}
              </select>
            </label>
            {values.map((value, i) => {
              const key = valuePath + '/' + i;
              let title = 'Значение ' + number;
              if (list(op)) title += '.' + (i + 1);
              if (op === 'between') title = (i === 0 ? 'От ' : 'До ') + number;
              return (
                <div key={key} className={styles.operand} data-error-anchor>
                  <label>
                    {title}
                    <textarea
                      rows={1}
                      id={key}
                      name={key}
                      data-field={i === 0 ? valuePath : undefined}
                      value={value}
                      onChange={(e) =>
                        update({
                          values: values.map((item, j) => (i === j ? e.target.value : item)),
                        })
                      }
                    />
                  </label>
                  {list(op) && (
                    <button
                      aria-label={'Удалить значение ' + number + '.' + (i + 1)}
                      aria-disabled={values.length === 1}
                      {...removeAction(
                        valuePath,
                        i,
                        values.length,
                        () =>
                          values.length > 1 && update({ values: values.filter((_, j) => j !== i) }),
                      )}
                    >
                      <Trash2 size={14} />
                    </button>
                  )}
                </div>
              );
            })}
            {list(op) && (
              <button className={styles.operand} onClick={addValue}>
                <Plus size={14} />
                Добавить значение
              </button>
            )}
          </div>
        );
      })}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} />
        Добавить условие
      </button>
    </>
  );
}
