import { Copy } from 'lucide-react';
import { useState } from 'react';
import styles from './Profile.module.css';

export async function copySecret(value: string) {
  try {
    await navigator.clipboard.writeText(value);
    return 'Скопировано.';
  } catch {
    return 'Выделите и скопируйте текст вручную.';
  }
}

export function SecretCopy({
  value,
  label,
  autoNotice,
}: {
  value: string;
  label: string;
  autoNotice?: string;
}) {
  const [notice, setNotice] = useState<string>();

  return (
    <div className={styles.secret}>
      <code>{value}</code>
      <button type="button" onClick={() => void copySecret(value).then(setNotice)}>
        <Copy size={13} aria-hidden />
        {label}
      </button>
      <span role="status">{notice ?? autoNotice}</span>
    </div>
  );
}
