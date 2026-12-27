import { useCallback, useMemo, useLayoutEffect, useRef, useState } from 'react';
import { reportHeaders, type Base } from '../../../entities/report-draft';
import type { ParameterDraft } from '../../../features/report-parameters';
import { createSubmission } from '../../../features/submit-run';
import type { readError } from '../../../shared/api';
import { parameters } from './parameters';
import { readPreview } from '../api/preview';
import type { layout } from './layout/rows';

type Sample = ReturnType<typeof layout>['sample'];
type Snapshot = {
  text: string;
  node: string;
  edit: number;
  input: string;
  time: string;
  sample?: Sample;
};
type Result = Awaited<ReturnType<typeof readPreview>>;
type Attempt = Snapshot & {
  status: string;
  pending?: boolean;
  id?: string;
  result?: Result;
  error?: ReturnType<typeof readError> & { canRetry?: boolean };
};

export function usePreview(base: Base | undefined, version: number, connectionDraft?: string) {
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

  const discard = useCallback((id: string, status: string) => {
    set((old) => (old?.id === id ? { ...old, result: undefined, status } : old));
  }, []);

  async function run(start?: Snapshot) {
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
    const { node, edit, input, time, sample } = snapshot;
    const target = { node, edit, input, time, sample, text: snapshot.text };
    let id = start ? undefined : attempt?.id;
    function update(status: string) {
      if (!signal.aborted) set({ ...target, id, status, pending: true });
    }
    update(id ? 'Читаем результат…' : 'Отправляем…');
    try {
      if (!id) {
        const accepted = start
          ? await submission.start({
              headers: reportHeaders(base?.id, connectionDraft),
              // Сохраняем исходную запись чисел в DSL и параметрах.
              json: `{"mode":"preview","scope":"branch","node_id":${JSON.stringify(node)},"dsl":${start.text},${input.slice(1)}`,
            })
          : await submission.retry();
        id = accepted.run_id;
      }
      const result = await readPreview(id, node, signal, update);
      if (!signal.aborted) set({ ...target, id, status: 'Готово', result });
    } catch (error) {
      if (!signal.aborted)
        set({ ...target, id, status: 'Ошибка', error: error as Attempt['error'] });
    }
  }
  return { attempt, run, values, remember, discard };
}

export function useNodePreview(
  preview: ReturnType<typeof usePreview>,
  node: string,
  text: string,
  edit: number,
  disabled: boolean,
) {
  const { attempt, run } = preview;
  const form = useMemo(() => {
    if (disabled) return;
    const inputs = parameters(text).previewInputs();
    if (inputs) return { ...inputs, key: JSON.stringify(inputs) };
  }, [text, disabled]);
  const [input, setInput] = useState<string | null>(null);
  const current = attempt?.edit === edit && attempt.node === node;
  const inputErrors = current ? attempt.error?.fields : undefined;
  const stale = attempt && (!current || attempt.input !== input);
  const start =
    node && form && input && !attempt?.pending && (stale || !attempt?.error?.canRetry)
      ? (sample?: Sample) =>
          run({ node, text, edit, input, sample, time: new Date().toLocaleTimeString('ru-RU') })
      : undefined;
  const hint =
    !disabled && node && (!form || !input)
      ? 'Проверьте параметры отчёта' + (form ? ' на вкладке «Параметры».' : ' в свойствах.')
      : undefined;
  return { ...preview, node, disabled, form, input, setInput, inputErrors, stale, start, hint };
}
