import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { flushSync } from 'react-dom';
import { orderedFills, windowAggregates, windowOperations } from '../model/components';
import { orderActions, removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/order_by';
type Key = { column: string; direction?: string; nulls?: string };
type Props = {
  component: string;
  columns: string;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

export function RowOrder({ component, columns, properties, onChange }: Props) {
  const rank = component === 'xf.rank.filter';
  const grouped =
    orderedFills.has(component) ||
    windowAggregates.has(component) ||
    Object.hasOwn(windowOperations, component);
  const action = rank || grouped ? 'ключ сортировки' : 'ключ';
  const keys = (properties.order_by ?? []) as Key[];
  const change = (next: Key[]) => onChange('order_by', next);
  function add() {
    flushSync(() => change([...keys, { column: '' }]));
    document.getElementById(path + '/' + keys.length)?.focus();
  }

  function numberField(key: 'count' | 'seed', label: string) {
    return (
      <label>
        {label}
        <input
          type="number"
          min={rank ? 1 : 0}
          max={2147483647}
          required={key === 'count'}
          name={'/properties/' + key}
          value={String(properties[key] ?? '')}
          onChange={(e) =>
            onChange(key, e.target.value === '' ? undefined : e.target.valueAsNumber)
          }
        />
      </label>
    );
  }

  const count = numberField('count', 'Количество строк');
  if (component === 'xf.sample') {
    return (
      <>
        {count}
        {numberField('seed', 'Зерно выборки')}
        <p className={styles.help}>
          Чтобы повторить выборку, сохраните зерно и порядок строк на входе. Если поле пустое, зерно
          равно 0.
        </p>
      </>
    );
  }

  const sort = component === 'xf.sort' || grouped;
  let hint = 'При равных ключах сохраняется порядок входных строк.';
  if (rank)
    hint =
      'При равных значениях выбираются более ранние строки. Результат сохраняет порядок входа.';
  if (!keys.length && component === 'xf.aggwin')
    hint = 'Для итога по всей группе сортировка необязательна.';
  else if (!keys.length)
    hint =
      sort || rank
        ? 'Добавьте хотя бы один ключ сортировки.'
        : 'Без ключей результат зависит от порядка строк источника.';
  return (
    <>
      {!sort && count}
      <h3>Ключи сортировки</h3>
      <p className={styles.help}>{hint}</p>
      {keys.map((key, index) => {
        const base = path + '/' + index;
        const number = index + 1;
        const order = orderActions(path, index, keys.length, (delta) => {
          const next = keys.slice();
          next.splice(index, 1);
          next.splice(index + delta, 0, key);
          change(next);
        });
        function update(field: keyof Key, value: string) {
          change(keys.map((item, i) => (index === i ? { ...item, [field]: value } : item)));
        }
        function choice(
          field: 'direction' | 'nulls',
          title: string,
          fallback: string,
          options: Record<string, string>,
        ) {
          const value = key[field] ?? fallback;
          return (
            <label>
              {title} {number}
              <select
                name={base + '/' + field}
                value={value}
                onChange={(e) => update(field, e.target.value)}
              >
                {!Object.hasOwn(options, value) && (
                  <option disabled value={value}>
                    {value || 'Выберите'} · недоступно
                  </option>
                )}
                {Object.entries(options).map(([v, label]) => (
                  <option key={v} value={v}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
          );
        }
        return (
          <div className={styles.cast} key={index}>
            <label>
              Поле сортировки {number}
              <input
                required
                id={base}
                data-field={base}
                name={base + '/column'}
                list={columns}
                value={key.column ?? ''}
                onChange={(e) => update('column', e.target.value)}
              />
            </label>
            <div className={styles.field}>
              <button aria-label={'Поднять ' + action + ' ' + number} {...order.up}>
                <ArrowUp size={14} />
              </button>
              <button aria-label={'Опустить ' + action + ' ' + number} {...order.down}>
                <ArrowDown size={14} />
              </button>
              <button
                aria-label={'Удалить ' + action + ' ' + number}
                {...removeAction(path, index, keys.length, () =>
                  change(keys.filter((_, i) => i !== index)),
                )}
              >
                <Trash2 size={14} />
              </button>
            </div>
            {choice('direction', 'Направление', 'asc', {
              asc: 'По возрастанию',
              desc: 'По убыванию',
            })}
            {choice('nulls', 'Положение NULL', 'last', { first: 'В начале', last: 'В конце' })}
          </div>
        );
      })}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} /> Добавить {action}
      </button>
    </>
  );
}
