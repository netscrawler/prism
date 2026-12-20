import { useMemo, useLayoutEffect, useRef, useState } from 'react';
import { changes, inspect, useDraft, type Base, type Draft } from '../entities/report-draft';
import styles from './Transfer.module.css';

export function Transfer({
  draft,
  base,
  onClose,
}: {
  draft: Draft;
  base: Base;
  onClose: () => void;
}) {
  const differences = useMemo(
    () => changes(draft.text, base.text).map(({ key }) => key),
    [draft.text, base.text],
  );
  const dialog = useRef<HTMLDialogElement>(null);
  const { dispatch } = useDraft();
  const text = draft.transfer!.text;
  const stale = draft.transfer!.etag !== base.etag;
  const [error, setError] = useState('');
  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);
  function apply() {
    try {
      if (inspect(text).name !== inspect(base.text).name)
        throw new Error('Имя сохранённого отчёта менять нельзя.');
    } catch (e) {
      setError((e as Error).message);
      return;
    }
    dispatch({ type: 'open', base, owner: draft.owner });
    dispatch({ type: 'commit', text });
    onClose();
  }
  return (
    <dialog
      className={styles.transfer}
      ref={dialog}
      onCancel={onClose}
      aria-labelledby="transfer-title"
    >
      <h3 id="transfer-title">Перенос правок</h3>
      <p>
        Перенесите нужные изменения в текущую версию сервера. После применения она заменит черновик
        и его историю. Запись на сервер выполняется отдельно.
      </p>
      <p>
        {differences.length
          ? 'Различаются поля ' + differences.join(', ')
          : 'Применённый текст совпадает с текущей версией сервера.'}
      </p>
      <div>
        <label>
          Ваш черновик
          <textarea readOnly spellCheck={false} value={draft.buffer} />
        </label>
        <label>
          Новая редакция
          <textarea
            value={text}
            readOnly={stale}
            onChange={(event) =>
              dispatch({ type: 'transfer', value: { text: event.target.value, etag: base.etag } })
            }
            spellCheck={false}
          />
        </label>
      </div>
      {stale && (
        <p role="alert">
          Ревизия снова изменилась. Скопируйте нужные правки и откройте перенос заново.
        </p>
      )}
      {error && <p role="alert">{error}</p>}
      <footer>
        <button onClick={onClose}>Отмена</button>
        <button disabled={stale} onClick={apply}>
          Применить перенос
        </button>
      </footer>
    </dialog>
  );
}
