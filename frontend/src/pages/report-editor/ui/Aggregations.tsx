import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { flushSync } from 'react-dom';
import { orderActions, removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/aggregations';
const functions = {
  count: 'Количество строк',
  count_values: 'Количество значений',
  count_distinct: 'Количество разных значений',
  approx_count_distinct: 'Приближённое количество разных значений',
  sum: 'Сумма',
  avg: 'Среднее',
  min: 'Минимум',
  max: 'Максимум',
  first: 'Первое значение',
  last: 'Последнее значение',
  array_agg: 'Список значений',
};
type Aggregation = { func: string; column?: string; output: string };
type Props = {
  columns: string;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

export function Aggregations({ columns, properties, onChange }: Props) {
  const items = (properties.aggregations ?? []) as Aggregation[];
  const change = (next: Aggregation[]) => onChange('aggregations', next);
  function add() {
    flushSync(() => change([...items, { func: 'count', output: '' }]));
    document.getElementById(path + '/' + items.length)?.focus();
  }

  return (
    <>
      <h3>Показатели</h3>
      <p className={styles.help}>
        {items.length
          ? 'Подсчёт строк учитывает NULL, подсчёт значений пропускает NULL.'
          : 'Добавьте хотя бы один показатель.'}
      </p>
      {items.map((item, index) => {
        const base = path + '/' + index;
        const number = index + 1;
        let selected = item.func ?? '';
        if (selected === 'count_values') selected = '';
        else if (selected === 'count' && item.column !== undefined) selected = 'count_values';
        const order = orderActions(path, index, items.length, (delta) => {
          const next = items.slice();
          next.splice(index, 1);
          next.splice(index + delta, 0, item);
          change(next);
        });
        function update(next: Aggregation) {
          change(items.map((value, i) => (index === i ? next : value)));
        }
        function select(func: string) {
          if (func === 'count') update({ func, output: item.output });
          else
            update({
              ...item,
              func: func === 'count_values' ? 'count' : func,
              column: item.column ?? '',
            });
        }
        return (
          <div className={styles.cast} key={index}>
            <span>Показатель {number}</span>
            <div className={styles.field}>
              <button aria-label={'Переместить показатель ' + number + ' вверх'} {...order.up}>
                <ArrowUp size={14} />
              </button>
              <button aria-label={'Переместить показатель ' + number + ' вниз'} {...order.down}>
                <ArrowDown size={14} />
              </button>
              <button
                aria-label={'Удалить показатель ' + number}
                {...removeAction(path, index, items.length, () =>
                  change(items.filter((_, i) => i !== index)),
                )}
              >
                <Trash2 size={14} />
              </button>
            </div>
            <label>
              Функция {number}
              <select
                required
                id={base}
                data-field={base}
                name={base + '/func'}
                value={selected}
                onChange={(e) => select(e.target.value)}
              >
                {!Object.hasOwn(functions, selected) && (
                  <option disabled value={selected}>
                    {item.func || 'Выберите'} · недоступно
                  </option>
                )}
                {Object.entries(functions).map(([key, title]) => (
                  <option key={key} value={key}>
                    {title}
                  </option>
                ))}
              </select>
            </label>
            {selected !== 'count' && (
              <label>
                Поле {number}
                <input
                  required
                  name={base + '/column'}
                  list={columns}
                  value={item.column ?? ''}
                  onChange={(e) => update({ ...item, column: e.target.value })}
                />
              </label>
            )}
            <label>
              Имя результата {number}
              <input
                required
                name={base + '/output'}
                value={item.output ?? ''}
                onChange={(e) => update({ ...item, output: e.target.value })}
              />
            </label>
          </div>
        );
      })}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} /> Добавить показатель
      </button>
    </>
  );
}
