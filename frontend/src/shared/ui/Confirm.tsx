import { useLayoutEffect, useId, useRef, type ReactNode } from 'react';
import styles from './Confirm.module.css';

type Actions = {
  secondary?: ReactNode;
  onCancel: () => void;
  onConfirm: () => void;
};

export function LeaveConfirm({
  resourceWithReport,
  otherTabs,
  ...props
}: Actions & { resourceWithReport?: string; otherTabs?: 'other' | 'unknown' | 'clean' }) {
  return (
    <Confirm title="Уйти без сохранения?" action="Уйти без сохранения" cancel="Остаться" {...props}>
      <p>Несохранённые изменения будут потеряны.</p>
      {otherTabs && otherTabs !== 'clean' && (
        <p>
          {otherTabs === 'other'
            ? 'В других вкладках есть несохранённые изменения.'
            : 'Не удалось проверить правки в других вкладках.'}{' '}
          Чтобы продолжить работу, нажмите «Остаться» и переключитесь в нужную вкладку.
        </p>
      )}
      {resourceWithReport && <p>Вы потеряете правки {resourceWithReport} и черновик отчёта.</p>}
    </Confirm>
  );
}

export function Confirm({
  title,
  children,
  action,
  cancel = 'Отмена',
  secondary,
  onCancel,
  onConfirm,
}: Actions & {
  title: string;
  children: ReactNode;
  action: string;
  cancel?: string;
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
          {cancel}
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
