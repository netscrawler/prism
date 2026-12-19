import { Copy } from 'lucide-react';
import { useState } from 'react';
import styles from './Profile.module.css';

export function SecretCopy({ value, label }: { value: string; label: string }) {
  const [notice, setNotice] = useState('');

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setNotice('Скопировано.');
    } catch {
      setNotice('Выделите и скопируйте текст вручную.');
    }
  }

  return (
    <div className={styles.secret}>
      <code>{value}</code>
      <button type="button" onClick={() => void copy()}>
        <Copy size={13} aria-hidden />
        {label}
      </button>
      <span role="status">{notice}</span>
    </div>
  );
}
