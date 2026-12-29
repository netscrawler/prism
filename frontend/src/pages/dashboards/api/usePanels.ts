import { useDocumentVisibility } from '@mantine/hooks';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  isTemporaryReadError,
  readError,
  viewDashboard,
  type DashboardResult,
} from '../../../shared/api';
import type { Values } from '../model/filters';

type Panel = {
  result?: DashboardResult['panels'][string];
  received?: Date;
  error?: string;
  checked?: number;
  loading?: boolean;
};

export function usePanels(
  id: string,
  version: number,
  intervals: Map<string, number>,
  restart: (error?: Error) => void,
  values: Values,
  saved?: Map<string, Panel>,
) {
  const [panels, setPanels] = useState(() => {
    const initial = new Map(saved);
    initial.forEach((panel, key) => {
      if (panel.loading) initial.set(key, { ...panel, loading: false, checked: undefined });
    });
    return initial;
  });
  const [selection, setSelection] = useState(values);
  if (selection !== values) {
    setSelection(values);
    setPanels(new Map());
  }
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

  function update(ids: string[], change: (item: Panel, key: string) => Panel) {
    setPanels((previous) => {
      const next = new Map(previous);
      for (const key of ids) next.set(key, change(previous.get(key) ?? {}, key));
      return next;
    });
  }

  async function load(ids: string[]) {
    const request = controller.current!;
    if (request.signal.aborted || document.hidden) return;
    update(ids, (item) => ({ ...item, loading: true }));
    const response = await viewDashboard({
      path: { id },
      body: { panels: ids, values },
      signal: request.signal,
    });
    if (request.signal.aborted) return;
    const failure = response.data ? undefined : readError(response);
    if (failure && !isTemporaryReadError(failure)) {
      request.abort();
      const reload =
        failure.status === 409 ||
        (failure.status === 422 &&
          (!Object.keys(values).length ||
            failure.fields.some((field) => field.code === 'invalid_panel')));
      restart(reload ? undefined : failure);
      return;
    }
    if (response.data && response.data.version !== version) {
      request.abort();
      restart();
      return;
    }

    const received = new Date();
    const checked = received.getTime();
    update(ids, (last, key) => {
      const result = response.data?.panels[key];
      const error = failure?.message ?? result?.error;
      return error || !result
        ? { ...last, checked, loading: false, error: error ?? 'Нет ответа для панели.' }
        : { result, received, checked };
    });
  }

  useEffect(() => {
    if (visibility !== 'visible') return;
    function schedule() {
      const due: string[] = [];
      const now = Date.now();
      let next = Infinity;
      for (const key of visible) {
        const panel = panels.get(key);
        if (panel?.loading) continue;
        const minutes = intervals.get(key) ?? intervals.get('') ?? 0;
        if (panel?.checked === undefined) due.push(key);
        else if (minutes) {
          const delay = panel.checked + minutes * 60000 - now;
          if (delay <= 0) due.push(key);
          else next = Math.min(next, delay);
        }
      }
      if (due.length) void load(due);
      else if (next !== Infinity) timer = setTimeout(schedule, next);
    }
    let timer: ReturnType<typeof setTimeout>;
    schedule();
    return () => clearTimeout(timer);
  }, [visibility, visible, panels, intervals]);

  function refresh(key?: string) {
    update(key ? [key] : [...panels.keys()], (item) => ({ ...item, checked: undefined }));
  }
  return { panels, observe, refresh };
}
