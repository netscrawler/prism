import { useState } from 'react';
import styles from './RequestId.module.css';

export function RequestId({ requestId }: { requestId: string }) {
  const [status, setStatus] = useState('');

  async function copy() {
    try {
      await navigator.clipboard.writeText(requestId);
      setStatus('Код запроса скопирован.');
    } catch {
      setStatus('Выделите и скопируйте код запроса вручную.');
    }
  }

  return (
    <div className={styles.requestId}>
      <p>
        Код запроса <code>{requestId}</code>
      </p>
      <button type="button" onClick={() => void copy()}>
        Скопировать код запроса
      </button>
      {status && <p role="status">{status}</p>}
    </div>
  );
}
