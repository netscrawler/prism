import { Copy } from 'lucide-react';
import { useState } from 'react';
import styles from './Profile.module.css';

export async function copySecret(value: string, onCopied?: () => void) {
  try {
    await navigator.clipboard.writeText(value);
  } catch {
    return 'Выделите и скопируйте текст вручную.';
  }
  onCopied?.();
  return 'Скопировано.';
}

export function SecretCopy({
  value,
  label,
  autoNotice,
  onCopied,
}: {
  value: string;
  label: string;
  autoNotice?: string;
  onCopied?: () => void;
}) {
  const [notice, setNotice] = useState<string>();

  return (
    <div className={styles.secret}>
      <code>{value}</code>
      <button type="button" onClick={() => void copySecret(value, onCopied).then(setNotice)}>
        <Copy size={13} aria-hidden />
        {label}
      </button>
      <span role="status">{notice ?? autoNotice}</span>
    </div>
  );
}
