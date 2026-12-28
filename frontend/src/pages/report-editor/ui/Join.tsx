import { Plus, Trash2 } from 'lucide-react';
import { useId } from 'react';
import { flushSync } from 'react-dom';
import type { FieldListProps } from './FieldList';
import { RowActions } from './RowActions';
import { removeAction } from './listActions';
import styles from './NodeForm.module.css';

const sides = ['left', 'right'] as const;
const types = {
  inner: 'Только совпадения',
  left: 'Все строки слева',
  right: 'Все строки справа',
  full: 'Все строки обеих таблиц',
};
const help: Record<string, string> = {
  'xf.join': 'Каждое совпадение даёт отдельную строку.',
  'xf.join.cross':
    'Число строк слева × число строк справа — не более 100 000 строк. Имена полей двух таблиц должны различаться.',
  'xf.lookup':
    'Все строки слева сохранятся. Каждое совпадение в справочнике даст отдельную строку.',
  'xf.semi': 'Останутся только строки слева с совпадением. Повторы справа не добавят строк.',
  'xf.anti': 'Останутся только строки слева без совпадений. Повторы справа не влияют на результат.',
};
export type Pair = { left: string; right: string };

export function Join({ component, inputs, properties, onChange }: FieldListProps) {
  const tables = useId();
  const type = String(properties.join_type ?? '');
  const pairs = (properties.keys ?? []) as Pair[];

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
      {component !== 'xf.join.cross' && (
        <>
          <h3>Пары ключей</h3>
          <p className={styles.help}>
            Типы полей в каждой паре должны совпадать. NULL не совпадает даже с NULL.
          </p>
          <JoinKeys
            path="/properties/keys"
            pairs={pairs}
            left={inputs.fieldsByTable.get(String(properties.left_table ?? ''))}
            right={inputs.fieldsByTable.get(String(properties.right_table ?? ''))}
            onChange={(next) => onChange('keys', next)}
          />
        </>
      )}
    </>
  );
}

type KeyProps = {
  path: string;
  lookup?: number;
  pairs: Pair[];
  left?: string[];
  right?: string[];
  onChange: (next: Pair[]) => void;
};

export function JoinKeys({ path, lookup, pairs, left, right, onChange }: KeyProps) {
  const tables = useId();
  function add() {
    flushSync(() => onChange([...pairs, { left: '', right: '' }]));
    document.getElementById(path + '/' + pairs.length)?.focus();
  }
  const titles = lookup
    ? { left: 'Основное поле', right: 'Поле справочника' }
    : { left: 'Левое поле', right: 'Правое поле' };
  return (
    <>
      {sides.map((side) => (
        <datalist key={side} id={tables + side}>
          {Array.from(new Set(side === 'left' ? left : right)).map((name) => (
            <option key={name} value={name} />
          ))}
        </datalist>
      ))}
      {pairs.map((pair, index) => {
        const number = (lookup ? lookup + '.' : '') + (index + 1);
        const base = path + '/' + index;
        return (
          <div key={index} data-error-anchor className={lookup ? styles.keyPair : styles.pair}>
            {sides.map((side) => {
              const left = side === 'left';
              const title = titles[side];
              return (
                <label key={side}>
                  {index === 0 && title}
                  <input
                    required
                    id={left ? base : undefined}
                    data-field={left ? base : undefined}
                    aria-label={title + ' ' + number}
                    name={base + '/' + side}
                    list={tables + side}
                    value={pair[side] ?? ''}
                    onChange={(e) =>
                      onChange(
                        pairs.map((item, i) =>
                          index === i ? { ...item, [side]: e.target.value } : item,
                        ),
                      )
                    }
                  />
                </label>
              );
            })}
            {lookup ? (
              <RowActions
                path={path}
                items={pairs}
                index={index}
                label={'пару ' + number}
                onChange={onChange}
              />
            ) : (
              <button
                aria-label={'Удалить пару ' + number}
                {...removeAction(path, index, pairs.length, () =>
                  onChange(pairs.filter((_, i) => i !== index)),
                )}
              >
                <Trash2 size={14} />
              </button>
            )}
          </div>
        );
      })}
      <button
        aria-label={lookup ? 'Добавить пару в справочник ' + lookup : undefined}
        id={'add-' + path}
        data-field={path}
        onClick={add}
      >
        <Plus size={14} /> Добавить пару
      </button>
    </>
  );
}
