import { useMediaQuery } from '@mantine/hooks';
import type { ReactNode } from 'react';
import styles from './Profile.module.css';

export function ProfileDetails({ children }: { children: ReactNode }) {
  const compact = useMediaQuery('(max-width: 767px)', undefined, {
    getInitialValueInEffect: false,
  });
  return (
    <tr>
      <td className={styles.details} colSpan={compact ? 3 : 5}>
        <dl className={styles.facts}>{children}</dl>
      </td>
    </tr>
  );
}
