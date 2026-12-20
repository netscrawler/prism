import { useLayoutEffect, useRef, useState } from 'react';
import type { Base } from '../../../entities/report-draft';
import type { ParameterDraft } from '../../../features/report-parameters';
import { createSubmission } from '../../../features/submit-run';
import type { readError } from '../../../shared/api';
import { readPreview } from '../api/preview';

type Snapshot = { node: string; edit: number; input: string; time: string };
type Result = Awaited<ReturnType<typeof readPreview>>;
type Attempt = Snapshot & {
  status: string;
  pending?: boolean;
  id?: string;
  result?: Result;
  error?: ReturnType<typeof readError> & { canRetry?: boolean };
};

export function usePreview(base: Base | undefined, version: number) {
  const [attempt, set] = useState<Attempt>();
  const [values, remember] = useState<{ key: string; draft: ParameterDraft }>();
  const request = useRef<{
    controller: AbortController;
    submission: ReturnType<typeof createSubmission>;
  } | null>(null);
  useLayoutEffect(() => {
    set(undefined);
    remember(undefined);
    return () => {
      request.current?.controller.abort();
      request.current = null;
    };
  }, [base, version]);

  useLayoutEffect(() => {
    const expires = attempt?.result?.expires;
    if (!expires) return;
    function expire() {
      if (expires && Date.now() >= expires)
        set((old) =>
          old?.result?.expires === expires
            ? { ...old, result: undefined, status: 'Срок предпросмотра истёк' }
            : old,
        );
    }
    const timer = setTimeout(expire, Math.max(0, expires - Date.now()));
    document.addEventListener('visibilitychange', expire);
    return () => {
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', expire);
    };
  }, [attempt?.result?.expires]);

  async function run(start?: Snapshot & { text: string }) {
    if (start) {
      request.current?.controller.abort();
      const controller = new AbortController();
      request.current = { controller, submission: createSubmission(controller.signal) };
    }
    const snapshot = start ?? attempt;
    if (!snapshot || !request.current) return;
    const {
      controller: { signal },
      submission,
    } = request.current;
    const { node, edit, input, time } = snapshot;
    let id = start ? undefined : attempt?.id;
    function update(status: string) {
      if (!signal.aborted) set({ node, edit, input, time, id, status, pending: true });
    }
    update(id ? 'Читаем результат…' : 'Отправляем…');
    try {
      if (!id) {
        const accepted = start
          ? await submission.start({
              // Сохраняем исходную запись чисел в DSL и параметрах.
              json: `{"mode":"preview","scope":"branch","node_id":${JSON.stringify(node)},"dsl":${start.text},${input.slice(1)}`,
            })
          : await submission.retry();
        id = accepted.run_id;
      }
      const result = await readPreview(id, node, signal, update);
      if (!signal.aborted) set({ node, edit, input, time, id, status: 'Готово', result });
    } catch (error) {
      if (!signal.aborted)
        set({ node, edit, input, time, id, status: 'Ошибка', error: error as Attempt['error'] });
    }
  }
  return { attempt, run, values, remember };
}
