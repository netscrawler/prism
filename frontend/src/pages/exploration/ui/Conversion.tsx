import { useLayoutEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import {
  createDataset,
  createReport,
  readError,
  type ExecuteExplorationResponse,
} from '../../../shared/api';
import { convertDataset, convertReport } from '../model/conversion';
import type { TransferRequest } from '../model/transfer';
import { defaultChart } from './Charts';
import type { CheckExport } from './Export';
import { hasLocalSteps } from './Rows';
import css from './Result.module.css';

// Перепроверка сессии после 403 временно убирает форму вместе с результатом.
const drafts = new WeakMap<ExecuteExplorationResponse, { target: string; name: string }>();

export function hasConversionDraft(data?: ExecuteExplorationResponse) {
  return !!data && drafts.has(data);
}

type Props = {
  steps?: TransferRequest[];
  data: ExecuteExplorationResponse;
  saved: unknown;
  chart: boolean;
  checkExport: CheckExport;
};

export function Conversion({ steps, data, saved, chart, checkExport }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const pending = useRef<AbortController>(null);
  const { state, clearFailure } = useSessionState();
  const draft = drafts.get(data);
  const [target, setTarget] = useState(draft?.target ?? 'datasets');
  const [name, setName] = useState(draft?.name ?? '');
  const [error, setError] = useState(draft ? state.failure?.message : '');
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState('');
  const report = target === 'reports';

  useBeforeSessionCheck(() => {
    if (dialog.current?.open) drafts.set(data, { target, name });
  });
  useLayoutEffect(() => {
    setBusy(false);
    const current = dialog.current;
    if (drafts.delete(data)) current?.showModal();
    return () => {
      pending.current?.abort();
      current?.close();
    };
  }, [data]);

  function reset() {
    clearFailure('/api/v1/' + target);
    setError('');
    setCreated('');
  }

  async function submit() {
    if (busy || created || !name.trim()) return;
    if (!steps) return setError('Используйте постоянный источник без чувствительных параметров.');
    if (hasLocalSteps(data))
      return setError('Перенесите изменения колонок и фильтры в запрос и выполните его снова.');
    const request = new AbortController();
    pending.current = request;
    const { signal } = request;
    reset();
    setBusy(true);
    try {
      const body = report
        ? convertReport(steps, data, name.trim(), saved ?? (chart ? defaultChart(data) : undefined))
        : convertDataset(steps, data, name.trim());
      if (!(await checkExport(signal)))
        throw new Error('Не удалось подтвердить доступ. Проверьте сессию и права на данные.');
      if (signal.aborted) return;
      const result =
        'dsl' in body
          ? await createReport({ body, signal })
          : await createDataset({ body, signal });
      if (!result.data) throw readError(result);
      if (!signal.aborted) setCreated(result.data.id);
    } catch (e) {
      if (!signal.aborted) setError(e instanceof Error ? e.message : 'Не удалось создать объект.');
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  }

  return (
    <>
      <button aria-haspopup="dialog" onClick={() => dialog.current?.showModal()}>
        Создать из результата
      </button>
      <dialog
        ref={dialog}
        className={css.card}
        aria-label="Создать из результата"
        onCancel={(event) => {
          if (busy) event.preventDefault();
        }}
        onClose={reset}
      >
        <strong>Создать из результата</strong>
        <form
          className={css.action}
          onChange={reset}
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <label>
            Создать объект
            <select
              disabled={busy}
              value={target}
              onChange={(event) => setTarget(event.target.value)}
            >
              <option value="datasets">Набор данных</option>
              <option value="reports">Отчёт</option>
            </select>
          </label>
          <label>
            Название
            <input
              required
              value={name}
              disabled={busy}
              onChange={(event) => setName(event.target.value)}
            />
          </label>
          {report && (
            <small>До 64 символов. Латинские буквы, цифры, точка, дефис и подчёркивание.</small>
          )}
          {error && <span role="alert">{error}</span>}
          <div className={css.tools}>
            {created ? (
              <span role="status">
                <Link to={'/' + target + '/' + created + '/edit'}>
                  {report ? 'Открыть отчёт' : 'Открыть набор'}
                </Link>
              </span>
            ) : (
              <button type="submit" disabled={busy || !name.trim()}>
                {busy ? 'Создаём…' : 'Создать'}
              </button>
            )}
            <button type="button" disabled={busy} onClick={() => dialog.current?.close()}>
              {created ? 'Закрыть' : 'Отмена'}
            </button>
          </div>
        </form>
      </dialog>
    </>
  );
}
