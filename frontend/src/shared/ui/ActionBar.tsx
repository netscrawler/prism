import type { ReactNode } from 'react';
import styles from './ActionBar.module.css';

export function ActionBar({
  children,
  'aria-label': label = 'Действия страницы',
}: {
  children: ReactNode;
  'aria-label'?: string;
}) {
  return (
    <nav className={styles.bar} aria-label={label}>
      {children}
    </nav>
  );
}
