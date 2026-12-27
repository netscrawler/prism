import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { reviewReport, inspect, useDraft, type Base, type Draft } from '../entities/report-draft';
import { RevisionReview } from '../shared/ui/RevisionReview';
import styles from '../shared/ui/ReportReview.module.css';

export function Transfer({
  draft,
  base,
  onClose,
  pending,
}: {
  draft: Draft;
  base: Base;
  onClose: () => void;
  pending: boolean;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const { dispatch } = useDraft();
  const [error, setError] = useState('');
  const review = useMemo(
    () => reviewReport(draft.base.text, draft.text, base.text),
    [draft.base.text, draft.text, base.text],
  );
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, []);
  function discard() {
    dispatch({ type: 'open', base, owner: draft.owner });
  }
  function apply(selected: Set<string>) {
    try {
      const text = review.merge(selected);
      if (inspect(text).name !== inspect(base.text).name)
        throw new Error('Имя сохранённого отчёта менять нельзя.');
      discard();
      if (draft.connectionDraft) dispatch({ type: 'connectionDraft', id: draft.connectionDraft });
      dispatch({ type: 'commit', text });
    } catch (e) {
      setError((e as Error).message);
    }
  }
  return (
    <dialog
      className={styles.save}
      ref={dialog}
      onCancel={onClose}
      aria-labelledby="transfer-title"
    >
      <h3 id="transfer-title">Перенос правок</h3>
      <div className={styles.review}>
        {draft.text !== draft.buffer ? (
          <>
            <p role="alert">Примените или сбросьте изменения JSON перед переносом.</p>
            <button onClick={onClose}>Вернуться в редактор</button>
          </>
        ) : (
          <>
            <p>
              После переноса история начнётся с ревизии {base.revision}. Перенос можно отменить
              одним шагом.
            </p>
            <details>
              <summary>Полный JSON</summary>
              <h4>Было</h4>
              <pre>{draft.base.text}</pre>
              <h4>Мой вариант</h4>
              <pre>{draft.text}</pre>
              <h4>На сервере</h4>
              <pre>{base.text}</pre>
            </details>
            <RevisionReview
              fields={review.fields}
              initialChoices={
                draft.transfer?.etag === base.etag ? draft.transfer?.choices : undefined
              }
              onChoose={(choices) =>
                dispatch({ type: 'transfer', value: { choices, etag: base.etag } })
              }
              disabled={pending}
              onCancel={onClose}
              onDiscard={discard}
              onApply={apply}
            />
            {error && <p role="alert">{error}</p>}
          </>
        )}
      </div>
    </dialog>
  );
}
