import { useEffect, useId, useRef, type ReactNode } from 'react';
import styles from './Profile.module.css';

export function Confirm({
  title,
  children,
  action,
  onCancel,
  onConfirm,
}: {
  title: string;
  children: ReactNode;
  action: string;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    dialog.current?.showModal();
  }, []);

  function cancel() {
    dialog.current?.close();
    onCancel();
  }

  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby={id}
      aria-describedby={id + '-detail'}
      onCancel={(event) => {
        event.preventDefault();
        cancel();
      }}
    >
      <h3 id={id}>{title}</h3>
      <div id={id + '-detail'}>{children}</div>
      <div className={styles.actions}>
        <button type="button" onClick={cancel}>
          Отмена
        </button>
        <button
          type="button"
          onClick={() => {
            dialog.current?.close();
            onConfirm();
          }}
        >
          {action}
        </button>
      </div>
    </dialog>
  );
}
