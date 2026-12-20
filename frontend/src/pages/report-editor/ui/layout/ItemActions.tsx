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
  return (
    <div className={styles.bar}>
      <button
        disabled={!index}
        aria-label={label + ' выше'}
        onClick={() => move([key], index, index - 1)}
      >
        <ArrowUp size={15} />
      </button>
      <button
        disabled={index === items.length - 1}
        aria-label={label + ' ниже'}
        onClick={() => move([key], index, index + 1)}
      >
        <ArrowDown size={15} />
      </button>
      <button
        aria-label={'Удалить ' + remove + ' ' + (index + 1)}
        onClick={() => set([key, index], undefined)}
      >
        <Trash2 size={15} />
      </button>
    </div>
  );
}
