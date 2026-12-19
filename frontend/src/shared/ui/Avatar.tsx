import styles from './Avatar.module.css';

export function Avatar({ name, large = false }: { name: string; large?: boolean }) {
  const initials = name
    .split(/\s+/, 2)
    .map((part) => Array.from(part)[0])
    .join('')
    .toUpperCase();
  return (
    <span aria-hidden={large} className={large ? styles.large : styles.avatar}>
      {initials}
    </span>
  );
}
