import { useEffectEvent, useCallback, useMemo, useLayoutEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useBeforeSessionCheck } from '../../../entities/session';
import { reportHeaders, type Base } from '../../../entities/report-draft';
import type { ParameterDraft } from '../../../features/report-parameters';
import { createSubmission } from '../../../features/submit-run';
import type { readError } from '../../../shared/api';
import { parameters } from './parameters';
import { readPreview } from '../api/preview';
import type { layout } from './layout/rows';
import type { sourceSample } from './sourceSample';

type Sample = ReturnType<typeof layout>['sample'];
type Snapshot = {
  text: string;
  node: string;
  edit: number;
  input: string;
  time: string;
  sample?: Sample;
  sourceKey?: string;
  auto?: boolean;
};
type Result = Awaited<ReturnType<typeof readPreview>>;
type Attempt = Snapshot & {
  status: string;
  pending?: boolean;
  id?: string;
  result?: Result;
  error?: ReturnType<typeof readError> & { canRetry?: boolean };
};

type Selection = { key: string; draft: ParameterDraft };
type SourceRequest = { key: string; time: string; id?: string; failure?: string };
type PreviewSession = {
  base?: Base;
  draft?: string;
  requested: Map<string, SourceRequest>;
  values?: Selection;
};

export function usePreview(base: Base | undefined, version: number, connectionDraft?: string) {
  const [attempt, set] = useState<Attempt>();
  const [values, remember] = useState<Selection>();
  const request = useRef<{
    controller: AbortController;
    submission: ReturnType<typeof createSubmission>;
  } | null>(null);
  const draft = useRef<string>(undefined);
  const requested = useRef(new Map<string, SourceRequest>());
  const client = useQueryClient();
  // Проверка сеанса размонтирует редактор. Сохраняем ввод и ссылки на пробы без строк.
  useBeforeSessionCheck(() => {
    client.setQueryData<PreviewSession>(['source-samples', version], {
      base,
      draft: draft.current,
      requested: requested.current,
      values,
    });
  });
  const reset = useCallback(() => {
    request.current?.controller.abort();
    request.current = null;
    requested.current = new Map();
    draft.current = undefined;
    set(undefined);
    remember(undefined);
  }, []);
  useLayoutEffect(() => {
    reset();
    const queryKey = ['source-samples', version];
    const saved = client.getQueryData<PreviewSession>(queryKey);
    client.removeQueries({ queryKey });
    if (saved && saved.base === base) {
      draft.current = saved.draft;
      requested.current = saved.requested;
      remember(saved.values);
    }
    return () => {
      request.current?.controller.abort();
      request.current = null;
    };
  }, [base, version, reset, client]);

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

  async function run(start?: Snapshot, existing?: SourceRequest) {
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
    const { node, edit, input, time, sample, sourceKey, auto } = snapshot;
    const target = { node, edit, input, time, sample, sourceKey, auto, text: snapshot.text };
    if (existing && !existing.id) {
      set({
        ...target,
        status:
          existing.failure ?? 'Результат отправки неизвестен. Проверьте журнал перед повтором.',
      });
      return;
    }
    let id = start ? existing?.id : attempt?.id;
    function update(status: string) {
      if (!signal.aborted) set({ ...target, id, status, pending: true });
    }
    update(id ? 'Читаем результат…' : 'Отправляем…');
    try {
      if (!id) {
        const body = { mode: 'preview', scope: 'branch', node_id: node };
        if (sourceKey) {
          requested.current.set(node, { key: sourceKey, time });
          draft.current ??= crypto.randomUUID();
          Object.assign(body, { sample: auto ? 'auto' : 'manual', sample_draft_id: draft.current });
        }
        const accepted = start
          ? await submission.start({
              headers: reportHeaders(base?.id, connectionDraft),
              // Сохраняем исходную запись чисел в DSL и параметрах.
              json: `${JSON.stringify(body).slice(0, -1)},"dsl":${start.text},${input.slice(1)}`,
            })
          : await submission.retry();
        id = accepted.run_id;
        if (sourceKey && !signal.aborted) requested.current.set(node, { key: sourceKey, time, id });
      }
      const result = await readPreview(id, node, signal, update);
      if (!signal.aborted) set({ ...target, id, status: 'Готово', result });
    } catch (error) {
      if (signal.aborted) return;
      if (sourceKey && !id && error instanceof Error)
        requested.current.set(node, { key: sourceKey, time, failure: error.message });
      set({ ...target, id, status: 'Ошибка', error: error as Attempt['error'] });
    }
  }
  return { attempt, run, values, remember, discard, requested, reset };
}

export function useNodePreview(
  preview: ReturnType<typeof usePreview>,
  node: string,
  text: string,
  edit: number,
  disabled: boolean,
  source: ReturnType<typeof sourceSample>,
) {
  const { attempt, run } = preview;
  const form = useMemo(() => {
    if (disabled) return;
    const inputs = parameters(text).previewInputs();
    if (inputs) return { ...inputs, key: JSON.stringify(inputs) };
  }, [text, disabled]);
  const [input, setInput] = useState<string | null>(null);
  const sourceKey = source && form && input ? JSON.stringify([source.key, input]) : undefined;
  const current =
    attempt?.node === node &&
    (attempt.auto ? attempt.sourceKey === sourceKey : attempt.edit === edit);
  const inputErrors = current ? attempt.error?.fields : undefined;
  const stale = attempt && (!current || attempt.input !== input);
  const start =
    node && form && input && !attempt?.pending && (stale || !attempt?.error?.canRetry)
      ? (sample?: Sample, auto = false, existing?: SourceRequest) =>
          run(
            {
              node,
              text,
              edit,
              input,
              sample,
              sourceKey,
              auto,
              time: existing?.time ?? new Date().toLocaleTimeString('ru-RU'),
            },
            existing,
          )
      : undefined;
  const autoStart = useEffectEvent(() => {
    if (!sourceKey || (attempt?.node === node && attempt.sourceKey === sourceKey)) return;
    const saved = preview.requested.current.get(node);
    if (saved?.key === sourceKey) {
      void start?.(undefined, source?.auto, saved);
    } else if (source?.auto) void start?.(undefined, true);
  });
  useLayoutEffect(() => {
    if (!sourceKey || attempt?.pending) return;
    const timer = setTimeout(autoStart, 400);
    return () => clearTimeout(timer);
  }, [node, source?.auto, sourceKey, attempt?.pending]);
  const hint =
    !disabled && node && (!form || !input)
      ? 'Проверьте параметры отчёта' + (form ? ' на вкладке «Параметры».' : ' в свойствах.')
      : undefined;
  const visible =
    stale && attempt.auto ? { ...attempt, result: undefined, error: undefined } : attempt;
  return {
    ...preview,
    attempt: visible,
    node,
    disabled,
    form,
    input,
    setInput,
    inputErrors,
    stale,
    start,
    hint,
  };
}
