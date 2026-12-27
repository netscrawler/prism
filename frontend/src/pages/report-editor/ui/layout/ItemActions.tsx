import { orderActions, removeAction } from '../listActions';
import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react';
import type { BlockProps } from './fields';
import styles from './Layout.module.css';

const names = {
  columns: ['Столбец', 'столбец'],
  sort: ['Сортировка', 'сортировку'],
  conditional: ['Правило', 'правило'],
  series: ['Серия', 'серию'],
  thresholds: ['Порог', 'порог'],
} as const;
type Props = { list: keyof typeof names; index: number; editor: BlockProps };
export function ItemActions({ list: key, index, editor: { block, set, move } }: Props) {
  const [name, remove] = names[key];
  const label = name + ' ' + (index + 1);
  const items = block[key] as unknown[];
  const order = orderActions(key, index, items.length, (delta) =>
    move([key], index, index + delta),
  );
  return (
    <div className={styles.bar}>
      <button aria-label={label + ' выше'} {...order.up}>
        <ArrowUp size={15} />
      </button>
      <button aria-label={label + ' ниже'} {...order.down}>
        <ArrowDown size={15} />
      </button>
      <button
        aria-label={'Удалить ' + remove + ' ' + (index + 1)}
        {...removeAction(key, index, items.length, () => set([key, index], undefined))}
      >
        <Trash2 size={15} />
      </button>
    </div>
  );
}
