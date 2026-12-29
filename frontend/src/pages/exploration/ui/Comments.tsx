import { useMutation } from '@tanstack/react-query';
import { useLayoutEffect, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  createExplorationComment,
  listExplorationComments,
  pages,
  readError,
  type ExplorationComment,
  type ExplorationDocument,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import css from './Exploration.module.css';

export function Comments({
  onDirty,
  saved,
}: {
  onDirty: (value: boolean) => void;
  saved: ExplorationDocument;
}) {
  const { version } = useSessionState();
  const { tabs, active_tab } = saved.document;
  const path = { exploration_id: saved.id, version: saved.version };
  const [tabId, setTab] = useState(active_tab);
  const tab = tabs.find((item) => item.id === tabId) ?? tabs[0]!;
  const [step, setStep] = useState('');
  const [text, setText] = useState('');
  const dirty = !!text.trim();
  const comments = useSourceQuery(['exploration-comments', version, path], true, async (signal) => {
    const items = await pages<ExplorationComment>((query) =>
      listExplorationComments({ path, query, signal }),
    );
    return items.reverse();
  });
  useLayoutEffect(() => {
    onDirty(dirty);
    return () => onDirty(false);
  }, [dirty, onDirty]);
  const post = useMutation({
    mutationFn: async () => {
      const result = await createExplorationComment({
        path,
        body: { tab_id: tab.id, step_id: step || undefined, text: text.trim() },
      });
      if (!result.data) throw readError(result);
    },
    retry: false,
    onSuccess: () => {
      setText('');
      return comments.refetch();
    },
  });

  const labels = new Map(
    tabs.map((item, index) => [item.id, item.title || 'Вкладка ' + (index + 1)]),
  );
  return (
    <section aria-label="Комментарии" className={styles.page}>
      <h3>Комментарии к версии {saved.version}</h3>
      {(saved.level === 'edit' || saved.level === 'manage') && (
        <form
          className={styles.filters}
          inert={post.isPending}
          onSubmit={(event) => {
            event.preventDefault();
            if (text.trim()) post.mutate();
          }}
        >
          <label>
            Вкладка обсуждения
            <select
              value={tab.id}
              onChange={(e) => {
                setTab(e.target.value);
                setStep('');
              }}
            >
              {tabs.map(({ id }) => (
                <option key={id} value={id}>
                  {labels.get(id)}
                </option>
              ))}
            </select>
          </label>
          <label>
            К чему относится
            <select value={step} onChange={(e) => setStep(e.target.value)}>
              <option value="">Результат вкладки</option>
              {tab.steps?.map(({ id }) => (
                <option key={id} value={id}>
                  Шаг {id}
                </option>
              ))}
            </select>
          </label>
          <label className={css.fields}>
            Комментарий
            <textarea
              required
              maxLength={4000}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
          </label>
          <button className={styles.create} disabled={!text.trim()}>
            Отправить комментарий
          </button>
        </form>
      )}
      {post.error && <Failure error={post.error} />}
      {comments.error ? (
        <Failure error={comments.error} retry={() => comments.refetch()} />
      ) : !comments.data ? (
        <p role="status">Загружаем комментарии…</p>
      ) : !comments.data.length ? (
        <p>Комментариев пока нет.</p>
      ) : (
        <ul className={css.entries}>
          {comments.data.map((item) => (
            <li key={item.id}>
              <div>
                <strong>
                  {labels.get(item.tab_id)} ·{' '}
                  {item.step_id ? 'Шаг ' + item.step_id : 'Результат вкладки'}
                </strong>
                <p style={{ whiteSpace: 'pre-wrap' }}>{item.text}</p>
                <small>
                  {item.author_id ?? 'Удалённый пользователь'} ·{' '}
                  {new Date(item.created_at).toLocaleString('ru-RU')}
                </small>
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
