import { Plus, Trash2 } from 'lucide-react';
import { useId } from 'react';
import { flushSync } from 'react-dom';
import type { FieldListProps } from './FieldList';
import { removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/keys';
const sides = ['left', 'right'] as const;
const types = {
  inner: 'Только совпадения',
  left: 'Все строки слева',
  right: 'Все строки справа',
  full: 'Все строки обеих таблиц',
};
const help: Record<string, string> = {
  'xf.join': 'Каждое совпадение даёт отдельную строку.',
  'xf.lookup':
    'Все строки слева сохранятся. Каждое совпадение в справочнике даст отдельную строку.',
  'xf.semi': 'Останутся только строки слева с совпадением. Повторы справа не добавят строк.',
  'xf.anti': 'Останутся только строки слева без совпадений. Повторы справа не влияют на результат.',
};
type Pair = { left: string; right: string };

export function Join({ component, inputs, properties, onChange }: FieldListProps) {
  const tables = useId();
  const type = String(properties.join_type ?? '');
  const pairs = (properties.keys ?? []) as Pair[];

  function add() {
    flushSync(() => onChange('keys', [...pairs, { left: '', right: '' }]));
    document.getElementById(path + '/' + pairs.length)?.focus();
  }

  return (
    <>
      <datalist id={tables}>
        {inputs.tables.map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      {sides.map((side) => {
        const key = side + '_table';
        const table = String(properties[key] ?? '');
        return (
          <label key={side}>
            {side === 'left' ? 'Левая таблица' : 'Правая таблица'}
            <input
              required
              name={'/properties/' + key}
              list={tables}
              value={table}
              onChange={(e) => onChange(key, e.target.value)}
            />
            <datalist id={tables + side}>
              {Array.from(new Set(inputs.fieldsByTable.get(table))).map((name) => (
                <option key={name} value={name} />
              ))}
            </datalist>
          </label>
        );
      })}
      {component === 'xf.join' && (
        <label>
          Вид соединения
          <select
            required
            name="/properties/join_type"
            value={type}
            onChange={(e) => onChange('join_type', e.target.value)}
          >
            {!Object.hasOwn(types, type) && (
              <option disabled value={type}>
                {type ? type + ' · недоступно' : 'Выберите вид'}
              </option>
            )}
            {Object.entries(types).map(([key, title]) => (
              <option key={key} value={key}>
                {title}
              </option>
            ))}
          </select>
        </label>
      )}
      <p className={styles.help}>{help[component]}</p>
      <h3>Пары ключей</h3>
      <p className={styles.help}>
        Типы полей в каждой паре должны совпадать. NULL не совпадает даже с NULL.
      </p>
      {pairs.map((pair, index) => {
        const base = path + '/' + index;
        return (
          <div key={index} data-error-anchor className={styles.pair}>
            {sides.map((side) => {
              const left = side === 'left';
              const title = left ? 'Левое поле' : 'Правое поле';
              return (
                <label key={side}>
                  {index === 0 && title}
                  <input
                    required
                    id={left ? base : undefined}
                    data-field={left ? base : undefined}
                    aria-label={title + ' ' + (index + 1)}
                    name={base + '/' + side}
                    list={tables + side}
                    value={pair[side] ?? ''}
                    onChange={(e) =>
                      onChange(
                        'keys',
                        pairs.map((item, i) =>
                          index === i ? { ...item, [side]: e.target.value } : item,
                        ),
                      )
                    }
                  />
                </label>
              );
            })}
            <button
              aria-label={'Удалить пару ' + (index + 1)}
              {...removeAction(path, index, pairs.length, () =>
                onChange(
                  'keys',
                  pairs.filter((_, i) => i !== index),
                ),
              )}
            >
              <Trash2 size={14} />
            </button>
          </div>
        );
      })}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} /> Добавить пару
      </button>
    </>
  );
}
