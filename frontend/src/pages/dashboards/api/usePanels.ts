import { useDashboardRequest } from './useDashboardRequest';
import { useDocumentVisibility } from '@mantine/hooks';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { isTemporaryReadError, readError, type DashboardResult } from '../../../shared/api';
import type { Instance } from '../model/repeat';
import type { Values } from '../model/filters';

// В строках данных сохраняем целые идентификаторы до преобразования в Number.
function panelResponse(text: unknown): DashboardResult | undefined {
  if (typeof text !== 'string') return;
  try {
    if (!text.includes('"actions"')) return JSON.parse(text);
    return JSON.parse(
      text,
      function (this: unknown, _key: string, value: unknown, context?: { source?: string }) {
        if (
          typeof value === 'number' &&
          Number.isInteger(value) &&
          !Number.isSafeInteger(value) &&
          Array.isArray(this)
        )
          return context?.source ?? null;
        return value;
      },
    );
  } catch {
    return undefined;
  }
}

type Panel = {
  result?: DashboardResult['panels'][string];
  received?: Date;
  error?: string;
  checked?: number;
  loading?: symbol;
};

export function usePanels(
  id: string,
  version: number,
  intervals: Map<string, number>,
  restart: (error?: Error) => void,
  values: Values,
  instances: Map<string, Instance>,
  saved?: Map<string, Panel>,
) {
  const { requestDashboard, isPublic } = useDashboardRequest(id);
  const [panels, setPanels] = useState(() => {
    const initial = new Map(saved);
    initial.forEach((panel, key) => {
      if (panel.loading) initial.set(key, { ...panel, loading: undefined, checked: undefined });
    });
    return initial;
  });
  const [selection, setSelection] = useState(values);
  if (selection !== values) {
    setSelection(values);
    setPanels(new Map());
  }
  useLayoutEffect(() => {
    setPanels((prev) => {
      const removed = [...prev.keys()].filter((key) => key.startsWith('[') && !instances.has(key));
      if (!removed.length) return prev;
      const next = new Map(prev);
      for (const key of removed) next.delete(key);
      return next;
    });
  }, [instances]);
  const [visible, setVisible] = useState(new Set<string>());
  const visibility = useDocumentVisibility();
  const controller = useRef<AbortController>(null);
  useLayoutEffect(() => {
    const request = new AbortController();
    controller.current = request;
    return () => request.abort();
  }, [values]);

  const [observer] = useState(
    () =>
      new IntersectionObserver((entries) => {
        setVisible((previous) => {
          const next = new Set(previous);
          for (const { target, isIntersecting } of entries) {
            const panel = target.getAttribute('data-panel')!;
            if (isIntersecting && target.isConnected) next.add(panel);
            else next.delete(panel);
          }
          return next;
        });
      }),
  );

  const observe = useCallback(
    (element: HTMLElement | null) => {
      if (!element) return;
      observer.observe(element);
      return () => {
        observer.unobserve(element);
        setVisible((previous) => {
          const next = new Set(previous);
          next.delete(element.dataset.panel!);
          return next;
        });
      };
    },
    [observer],
  );

  function update(ids: string[], change: (item: Panel, key: string) => Panel, pending?: symbol) {
    setPanels((previous) => {
      const next = new Map(previous);
      for (const key of ids) {
        const item = previous.get(key);
        if (!pending || item?.loading === pending) next.set(key, change(item ?? {}, key));
      }
      return next;
    });
  }

  async function load(ids: string[]) {
    const request = controller.current!;
    if (request.signal.aborted || document.hidden) return;
    const repeat = instances.get(ids[0]!)?.repeat;
    const pending = Symbol();
    update(ids, (item) => ({ ...item, loading: pending }));
    const response = await requestDashboard({
      parseAs: 'text',
      body: { panels: ids.map((key) => instances.get(key)?.id ?? key), values, repeat },
      signal: request.signal,
    });
    if (request.signal.aborted) return;
    const data = panelResponse(response.data);
    const failure = data ? undefined : readError(response);
    const rejectedCopy =
      repeat &&
      failure?.status === 422 &&
      failure.fields.some((field) => field.field === 'repeat' && field.code === 'invalid_variable');
    if (failure && !rejectedCopy && !isTemporaryReadError(failure)) {
      request.abort();
      // Ссылка привязана к одной публикации. Перечитывание макета не исправит её параметры.
      if (isPublic) return restart(failure);
      const reload =
        failure.status === 409 ||
        (failure.status === 422 &&
          (!Object.keys(values).length ||
            failure.fields.some((field) => field.code === 'invalid_panel')));
      restart(reload ? undefined : failure);
      return;
    }
    if (data && data.version !== version) {
      request.abort();
      restart();
      return;
    }

    const received = new Date();
    const checked = received.getTime();
    update(
      ids,
      (last, key) => {
        const result = data?.panels[instances.get(key)?.id ?? key];
        const error = failure?.message ?? result?.error;
        return error || !result
          ? { ...last, checked, loading: undefined, error: error ?? 'Нет ответа для панели.' }
          : { result, received, checked };
      },
      pending,
    );
  }

  useEffect(() => {
    if (visibility !== 'visible') return;
    function schedule() {
      const due = new Map<string, string[]>();
      const now = Date.now();
      let next = Infinity;
      for (const key of visible) {
        if (key.startsWith('[') && !instances.has(key)) continue;
        const panel = panels.get(key);
        if (panel?.loading) continue;
        const minutes = intervals.get(key) ?? intervals.get('') ?? 0;
        if (panel?.checked === undefined) enqueue(key);
        else if (minutes) {
          const delay = panel.checked + minutes * 60000 - now;
          if (delay <= 0) enqueue(key);
          else next = Math.min(next, delay);
        }
      }
      function enqueue(key: string) {
        const batch = JSON.stringify(instances.get(key)?.repeat ?? null);
        if (!due.has(batch)) due.set(batch, []);
        due.get(batch)!.push(key);
      }
      if (due.size) for (const keys of due.values()) void load(keys);
      else if (next !== Infinity) timer = setTimeout(schedule, next);
    }
    let timer: ReturnType<typeof setTimeout>;
    schedule();
    return () => clearTimeout(timer);
  }, [visibility, visible, panels, intervals, instances, values]);

  function refresh(key?: string) {
    update(key ? [key] : [...panels.keys()], (item) => ({ ...item, checked: undefined }));
  }
  return { panels, observe, refresh };
}
