import { useEffectEvent, useCallback, useMemo, useLayoutEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import { reportHeaders, type Base } from '../../../entities/report-draft';
import type { ParameterDraft } from '../../../features/report-parameters';
import { createSubmission, useRetryExpired } from '../../../features/submit-run';
import { readError } from '../../../shared/api';
import type { ReportValues } from './components';
import { useGraphContracts } from './useGraphContracts';
import { parameters } from './parameters';
import { readPreview } from '../api/preview';
import type { layout } from './layout/rows';
import { previewSchemas, branchSources } from './sourceSample';

type Sample = ReturnType<typeof layout>['sample'];
type Snapshot = {
  origins: ReturnType<typeof branchSources>;
  formKey: string;
  text: string;
  node: string;
  edit: number;
  input: string;
  time: string;
  sample?: Sample;
  sourceKey?: string;
  sampleRuns?: Record<string, string>;
  auto?: boolean;
};
type Result = Awaited<ReturnType<typeof readPreview>>;
type Attempt = Snapshot & {
  status: string;
  pending?: boolean;
  id?: string;
  result?: Result;
  error?: ReturnType<typeof readError> & { canRetry?: boolean; unavailableSource?: string };
};

type Selection = { key: string; draft: ParameterDraft };
type SourceRequest = { key: string; time: string; id?: string; expires?: number; failure?: string };
type PreviewSession = {
  base?: Base;
  draft?: string;
  requested: Map<string, SourceRequest>;
  schemas: ReturnType<typeof previewSchemas>;
  values?: Selection;
};

export function usePreview(
  base: Base | undefined,
  version: number,
  connectionDraft?: string,
  text?: string,
) {
  const [input, setInput] = useState<string | null>(null);
  const { data: contracts } = useGraphContracts(version, false);
  const currentText = useRef(text);
  useLayoutEffect(() => {
    currentText.current = text;
  }, [text]);
  const [attempt, set] = useState<Attempt>();
  const [values, remember] = useState<Selection>();
  const request = useRef<{
    controller: AbortController;
    submission: ReturnType<typeof createSubmission>;
  } | null>(null);
  const draft = useRef<string>(undefined);
  const requested = useRef(new Map<string, SourceRequest>());
  const schemas = useRef(previewSchemas());
  const { state } = useSessionState();
  // При отказе проверка сеанса может размонтировать редактор раньше обработчика ответа.
  const [restoreSchemas] = useState(!state.failure);
  const client = useQueryClient();
  // Проверка сеанса размонтирует редактор. Сохраняем ввод и ссылки на пробы без строк.
  useBeforeSessionCheck(() => {
    client.setQueryData<PreviewSession>(['source-samples', version], {
      base,
      draft: draft.current,
      requested: requested.current,
      schemas: schemas.current,
      values,
    });
  });
  const reset = useCallback(() => {
    request.current?.controller.abort();
    request.current = null;
    requested.current = new Map();
    schemas.current.clear();
    draft.current = undefined;
    set(undefined);
    remember(undefined);
    setInput(null);
  }, []);
  useLayoutEffect(() => {
    reset();
    const queryKey = ['source-samples', version];
    const saved = client.getQueryData<PreviewSession>(queryKey);
    client.removeQueries({ queryKey });
    if (saved && saved.base === base) {
      draft.current = saved.draft;
      requested.current = saved.requested;
      if (restoreSchemas) schemas.current = saved.schemas;
      remember(saved.values);
    }
    return () => {
      request.current?.controller.abort();
      request.current = null;
    };
  }, [base, version, reset, client, restoreSchemas]);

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
    schemas.current.clear();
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
    const { node, edit, input, time, sample, sourceKey, auto, sampleRuns } = snapshot;
    const target = {
      origins: snapshot.origins,
      formKey: snapshot.formKey,
      node,
      edit,
      input,
      time,
      sample,
      sourceKey,
      auto,
      sampleRuns,
      text: snapshot.text,
    };
    if (existing && !existing.id) {
      if (existing.failure) set({ ...target, status: existing.failure });
      else {
        const error = Object.assign(readError({ error: undefined }), {
          message: 'Результат отправки неизвестен. Проверьте журнал перед повтором.',
          canRetry: false,
        });
        set({ ...target, status: 'Ошибка', error });
      }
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
        if (sampleRuns)
          Object.assign(body, { sample_runs: sampleRuns, sample_draft_id: draft.current });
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
      if (signal.aborted) return;
      if (sourceKey && result.artifact.sample) {
        requested.current.set(node, {
          key: sourceKey,
          time,
          id,
          expires: Date.parse(result.artifact.sample.expires_at),
        });
      }
      schemas.current.save(
        snapshot.origins,
        input,
        requested.current,
        result.expires,
        result.artifact.tables,
        currentText.current === snapshot.text ? snapshot.formKey : undefined,
      );
      set({ ...target, id, status: 'Готово', result });
    } catch (error) {
      if (signal.aborted) return;
      const failure = error as Attempt['error'];
      if (sourceKey && !id && failure?.canRetry === undefined && error instanceof Error)
        requested.current.set(node, { key: sourceKey, time, failure: error.message });
      if (failure?.status === 401 || failure?.status === 403 || failure?.status === 404)
        schemas.current.clear();
      const source = failure?.unavailableSource;
      if (source && sampleRuns) {
        const saved = requested.current.get(source);
        if (saved?.id && saved.id === sampleRuns[source]) {
          requested.current.set(source, {
            key: saved.key,
            time: saved.time,
            failure: refreshHint(source),
          });
        }
      }
      set({ ...target, id, status: 'Ошибка', error: failure });
    }
  }
  return {
    contracts,
    input,
    setInput,
    attempt,
    run,
    values,
    remember,
    discard,
    requested,
    reset,
    schemas,
  };
}

function refreshHint(id: string) {
  return 'Обновите выборку источника «' + id + '».';
}

function branchSamples(
  keys: Map<string, string>,
  requested: Map<string, SourceRequest>,
  input: string | null,
) {
  if (!input || !Array.from(keys.keys()).some((id) => requested.has(id))) return {};
  const sampleRuns: Record<string, string> = Object.create(null);
  let expires = Infinity;
  for (const [id, key] of keys) {
    const saved = requested.get(id);
    if (
      !saved?.id ||
      !saved.expires ||
      saved.expires <= Date.now() ||
      saved.key !== JSON.stringify([key, input])
    ) {
      return { hint: refreshHint(id) };
    }
    sampleRuns[id] = saved.id;
    expires = Math.min(expires, saved.expires);
  }
  return { sampleRuns, expires };
}

export type NodePreview = NonNullable<ReturnType<typeof useNodePreview>>;

export function useNodePreview(
  preview: ReturnType<typeof usePreview> | undefined,
  node: string,
  text: string,
  edit: number,
  disabled: boolean,
  origins: ReturnType<typeof branchSources>,
  showLayout: boolean,
) {
  const attempt = preview?.attempt;
  const retryExpired = useRetryExpired(attempt?.error);
  const { source, keys } = origins;
  const form = useMemo(() => {
    if (disabled) return;
    const inputs = parameters(text).previewInputs();
    if (inputs) return { ...inputs, key: JSON.stringify(inputs) };
  }, [text, disabled]);
  const input = preview?.input ?? null;
  const sourceKey = source && form && input ? JSON.stringify([source.key, input]) : undefined;
  const branch = preview ? branchSamples(keys, preview.requested.current, input) : {};
  const schemas = preview?.schemas.current.inputs(
    origins,
    form ? input : null,
    preview.requested.current,
    Date.now(),
  );
  const expires = Math.min(branch.expires ?? Infinity, schemas?.expires ?? Infinity);
  useExpiry(expires);
  const current =
    attempt?.node === node &&
    (attempt.auto ? attempt.sourceKey === sourceKey : attempt.edit === edit);
  const inputErrors = current ? attempt.error?.fields : undefined;
  const stale = attempt && (!current || attempt.input !== input);
  const start =
    preview &&
    node &&
    form &&
    input &&
    !branch.hint &&
    !attempt?.pending &&
    (stale || retryExpired || !attempt?.error?.canRetry)
      ? (sample?: Sample, auto = false, existing?: SourceRequest) =>
          preview.run(
            {
              node,
              origins,
              formKey: form.key,
              text,
              edit,
              input,
              sample,
              sourceKey,
              sampleRuns: branch.sampleRuns,
              auto,
              time: existing?.time ?? new Date().toLocaleTimeString('ru-RU'),
            },
            existing,
          )
      : undefined;
  const autoStart = useEffectEvent(() => {
    if (!preview || !sourceKey || (attempt?.node === node && attempt.sourceKey === sourceKey))
      return;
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
  if (!preview || !schemas) return;
  const hint =
    !disabled && node && (!form || !input)
      ? 'Проверьте параметры отчёта' + (form ? ' на вкладке «Параметры».' : ' в свойствах.')
      : branch.hint;
  const visible =
    stale && !showLayout && (attempt.sourceKey || attempt.sampleRuns)
      ? {
          ...attempt,
          result: undefined,
          error: current && attempt.error?.status === 422 ? attempt.error : undefined,
        }
      : attempt;
  return {
    ...preview,
    columns: schemas.columns,
    attempt: visible,
    retryExpired,
    node,
    disabled,
    form,
    inputErrors,
    stale,
    start,
    hint,
  };
}

function useExpiry(expires: number) {
  const [, refresh] = useState(0);
  useLayoutEffect(() => {
    if (!Number.isFinite(expires)) return;
    const timer = setTimeout(() => refresh((n) => n + 1), Math.max(0, expires - Date.now()));
    return () => clearTimeout(timer);
  }, [expires]);
}

// В свойствах читаем только схемы из уже выполненных проб.
export function useOptionColumns(
  preview: ReturnType<typeof usePreview>,
  text: string,
  model?: { report: ReportValues; optionNodes: string[] },
) {
  const data = preview.contracts;
  const fields =
    model?.optionNodes.length && data && preview.input !== null && parameters(text).previewInputs();
  const schemas =
    fields && data && model
      ? preview.schemas.current.inputs(
          {
            ...branchSources(model.report.nodes, '', data.catalog, data.dictionaries.connections),
            inputs: model.optionNodes,
          },
          preview.input,
          preview.requested.current,
          Date.now(),
          JSON.stringify(fields),
        )
      : undefined;
  useExpiry(schemas?.expires ?? Infinity);
  return (id: string, table: string) => schemas?.columns.get(id)?.get(table);
}
