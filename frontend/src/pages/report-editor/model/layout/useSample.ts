import { useLayoutEffect, useState } from 'react';
import { renderSample } from '../../api/preview';
import type { useNodePreview } from '../usePreview';
import type { layout } from './rows';

type Render = Awaited<ReturnType<typeof renderSample>>;

export function useSample(
  preview: ReturnType<typeof useNodePreview>,
  source?: ReturnType<typeof layout>['sample'],
) {
  const { node, attempt, input, disabled, discard } = preview;
  const current = attempt?.node === node && attempt.sample ? attempt : undefined;
  const stale = current && (current.input !== input || current.sample?.key !== source?.key);
  const result = !disabled && !stale ? current?.result : undefined;
  const id = result && current?.id;
  const raw = source?.layout;
  const title = source?.title;
  const original = current?.sample?.layout === raw && current?.sample?.title === title;
  const [render, setRender] = useState<Render | 'failed'>();

  useLayoutEffect(() => {
    setRender(undefined);
    if (!id || !raw || original) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(async () => {
      try {
        const output = await renderSample(id, node, raw, title, signal);
        if (!signal.aborted) setRender(output);
      } catch (error) {
        if (signal.aborted) return;
        const { status } = error as { status?: number };
        if (status === 410) discard(id, 'Срок предпросмотра истёк');
        else if (status === 401 || status === 403 || status === 404)
          discard(id, 'Выборка недоступна');
        else setRender('failed');
      }
    }, 200);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [discard, id, node, raw, title, original]);

  if (disabled) return {};
  if (stale) return { status: 'Выборка устарела' };
  if (current?.error && !original && !current.error.canRetry) return {};
  if (!current || !result) return { status: current?.status, error: current?.error };
  const page = original ? result.artifact : render;
  if (!page) return { pending: true, status: 'Обновляем макет…' };
  if (page === 'failed' || !page.html) return { failure: 'Не удалось отобразить макет' };
  const counts = result.artifact.tables.map(
    ({ name, rows, row_count }) =>
      name + ' · ' + (rows.length ? rows.length + ' из ' + row_count : 'Нет строк'),
  );
  return {
    page,
    errors: 'errors' in page ? page.errors : undefined,
    status: [result.artifact.sampled ? 'На выборке' : 'Выборка', current.time, ...counts].join(
      ' · ',
    ),
  };
}
