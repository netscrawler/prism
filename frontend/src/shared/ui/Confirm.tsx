import { useLayoutEffect, useId, useRef, type ReactNode } from 'react';
import styles from './Confirm.module.css';

export function Confirm({
  title,
  children,
  action,
  secondary,
  onCancel,
  onConfirm,
}: {
  title: string;
  children: ReactNode;
  action: string;
  secondary?: ReactNode;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement>(null);

  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);

  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby={id}
      aria-describedby={id + '-detail'}
      onCancel={(event) => {
        event.preventDefault();
        onCancel();
      }}
    >
      <h3 id={id}>{title}</h3>
      <div id={id + '-detail'}>{children}</div>
      <div className={styles.actions}>
        <button type="button" onClick={onCancel}>
          Отмена
        </button>
        {secondary}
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
