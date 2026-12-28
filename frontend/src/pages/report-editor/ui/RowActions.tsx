import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react';
import { orderActions, removeAction } from './listActions';
import styles from './NodeForm.module.css';

type Props<T> = {
  path: string;
  label: string;
  index: number;
  items: T[];
  errorTarget?: boolean;
  onChange: (items: T[]) => void;
};

export function RowActions<T>({ path, label, index, items, errorTarget, onChange }: Props<T>) {
  const order = orderActions(path, index, items.length, (delta) => {
    const next = items.slice();
    next.splice(index, 1);
    next.splice(index + delta, 0, items[index]!);
    onChange(next);
  });
  return (
    <div className={styles.rowActions}>
      <button aria-label={'Переместить ' + label + ' вверх'} {...order.up}>
        <ArrowUp size={14} />
      </button>
      <button aria-label={'Переместить ' + label + ' вниз'} {...order.down}>
        <ArrowDown size={14} />
      </button>
      <button
        aria-label={'Удалить ' + label}
        data-field={errorTarget ? path : undefined}
        {...removeAction(path, index, items.length, () =>
          onChange(items.filter((_, i) => i !== index)),
        )}
      >
        <Trash2 size={14} />
      </button>
    </div>
  );
}
