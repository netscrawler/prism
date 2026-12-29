import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router';
import { can, useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import {
  createDataset,
  createReport,
  listDashboards,
  pageParams,
  readError,
  type DashboardSummary,
  type ExecuteExplorationResponse,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Failure } from '../../../shared/ui/Failure';
import { Paging } from '../../../shared/ui/Paging';
import { saveBoard } from '../api/board';
import { charts } from '../model/charts';
import { convertDataset, convertReport } from '../model/conversion';
import type { TransferRequest } from '../model/transfer';
import { defaultChart, read } from './Charts';
import type { CheckExport } from './Export';
import { hasLocalSteps } from './Rows';
import css from './Result.module.css';

type Created = Awaited<ReturnType<typeof saveBoard>>;
type Draft = {
  target: string;
  name: string;
  page: number;
  id: string;
  index?: number;
  created?: Created;
};

// Перепроверка сессии после 403 временно убирает форму вместе с результатом.
const drafts = new WeakMap<ExecuteExplorationResponse, Draft>();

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

function CreatedLink({ target, created }: { target: string; created: Created }) {
  const { id, alert } = created;
  if (target === 'library') return <>Панель добавлена в библиотеку.</>;
  if (target === 'datasets' || target === 'reports')
    return (
      <Link to={'/' + target + '/' + id + '/edit'}>
        {target === 'reports' ? 'Открыть отчёт' : 'Открыть набор'}
      </Link>
    );
  return (
    <>
      {alert && <Link to={alert}>Настроить оповещение</Link>}{' '}
      <Link to={'/dashboards/' + id + '?edit=1'}>Открыть дашборд</Link>
    </>
  );
}

export function Conversion({ steps, data, saved, chart, checkExport }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const pending = useRef<AbortController>(null);
  const publishing = useRef<Created | undefined>(undefined);
  const { state, version, clearFailure } = useSessionState();
  const draft = drafts.get(data);
  const [target, setTarget] = useState(draft?.target ?? 'datasets');
  const [name, setName] = useState(draft?.name ?? '');
  const failure = state.failure;
  const [error, setError] = useState(draft ? failure?.message : '');
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState(draft?.created);
  const [page, setPage] = useState(draft?.page ?? 1);
  const [id, setId] = useState(draft?.id ?? '');
  const [selected, select] = useState(draft?.index);
  const report = target === 'reports';
  const append = target === 'append';
  const publish = target === 'alert';
  const hasNumber = data.columns.some(({ type }) => type === 'integer' || type === 'number');
  const canAlert = state.status === 'authenticated' && can(state.me, 'manage_delivery');
  const single = append || publish || target === 'library';
  const views = useMemo(
    () => saved ?? (chart ? defaultChart(data) : undefined),
    [saved, chart, data],
  );
  const settings = (single || target === 'dashboards') && read(views);
  const choices = useMemo(() => (single ? charts(data) : []), [single, data]);
  const index = selected ?? (settings ? settings.active : 0);

  const gauge =
    settings &&
    settings.items.some(
      ({ kind }, i) => (!single || i === index) && (kind === 'gauge' || kind === 'bar_gauge'),
    );

  const { limit } = pageParams();
  const denied = state.failure?.path === '/api/v1/dashboards';
  const list = useSourceQuery(
    ['exploration', version, 'editable', page],
    append && !denied,
    async (signal) => {
      const result = await listDashboards({ query: { limit, offset: (page - 1) * limit }, signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
  );
  if (append && list.data && page > 1 && (page - 1) * limit >= list.data.total) {
    setId('');
    setPage(1);
  }
  const items: DashboardSummary[] = list.data?.items ?? [];
  const boards = items.filter(
    ({ level }) => level === 'edit' || level === 'publish' || level === 'manage',
  );
  const ready =
    name.trim() &&
    (!publish || (canAlert && hasNumber)) &&
    (!append || (!denied && !list.isFetching && boards.some((board) => board.id === id)));

  useBeforeSessionCheck(() => {
    if (dialog.current?.open)
      drafts.set(data, {
        target,
        name,
        page,
        id,
        index: selected,
        created: created ?? publishing.current,
      });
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
    if (
      failure &&
      /^\/api\/v1\/(datasets|reports|library-panels|dashboards(?:\/[^/]+\/(draft|publish))?)$/.test(
        failure.path,
      )
    )
      clearFailure(failure.path);
    setError('');
    publishing.current = undefined;
    setCreated(undefined);
  }

  async function submit() {
    if (busy || created || !ready) return;
    if (!steps) return setError('Используйте постоянный источник без чувствительных параметров.');
    if (hasLocalSteps(data))
      return setError('Перенесите изменения колонок и фильтры в запрос и выполните его снова.');
    const request = new AbortController();
    pending.current = request;
    const { signal } = request;
    reset();
    setBusy(true);
    try {
      if (!(await checkExport(signal)))
        throw new Error('Не удалось подтвердить доступ. Проверьте сессию и права на данные.');
      if (signal.aborted) return;
      if (!report && target !== 'datasets') {
        const result = await saveBoard({
          target,
          steps,
          data,
          name: name.trim(),
          saved: views,
          index,
          id,
          signal,
          onCreated(id) {
            publishing.current = { id, error: 'Дашборд создан. Проверьте публикацию.' };
          },
        });
        if (!signal.aborted) setCreated(result);
        return;
      }
      const result = report
        ? await createReport({ body: convertReport(steps, data, name.trim(), views), signal })
        : await createDataset({ body: convertDataset(steps, data, name.trim()), signal });
      if (!result.data) throw readError(result);
      if (!signal.aborted) setCreated(result.data);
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
        onClose={() => {
          reset();
          select(undefined);
          if (append) setTarget('datasets');
        }}
      >
        <strong>Создать из результата</strong>
        <div className={css.action} onChange={reset}>
          <label>
            Создать объект
            <select
              disabled={busy}
              value={target}
              onChange={(event) => setTarget(event.target.value)}
            >
              <option value="datasets">Набор данных</option>
              <option value="reports">Отчёт</option>
              <option value="dashboards">Новый дашборд</option>
              <option value="append">Панель в дашборде</option>
              <option value="library">Панель в библиотеке</option>
              {canAlert && <option value="alert">Оповещение</option>}
            </select>
          </label>
          {append &&
            !denied &&
            (list.error ? (
              <Failure error={list.error} retry={() => list.refetch()} />
            ) : !list.data || list.isFetching ? (
              <span role="status">Загружаем дашборды…</span>
            ) : (
              <>
                {boards.length ? (
                  <label>
                    Дашборд
                    <select
                      disabled={busy}
                      value={id}
                      onChange={(event) => setId(event.target.value)}
                    >
                      <option value="">Выберите дашборд</option>
                      {boards.map((board) => (
                        <option key={board.id} value={board.id}>
                          {board.name} · {board.id.slice(0, 8)}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : (
                  <span role="status">Нет доступных для редактирования дашбордов.</span>
                )}
                {!busy && list.data.total > limit && (
                  <Paging
                    page={page}
                    total={list.data.total}
                    setPage={(next) => {
                      reset();
                      setId('');
                      setPage(next);
                    }}
                  />
                )}
              </>
            ))}
          {single && (
            <label>
              Представление
              <select
                disabled={busy || !settings}
                value={index}
                onChange={(event) => select(event.target.selectedIndex)}
              >
                {settings ? (
                  settings.items.map(({ kind }, i) => (
                    <option key={i} value={i}>
                      {i + 1} ·{' '}
                      {choices.find((choice) => choice.kind === kind)?.title ?? 'Недоступно'}
                    </option>
                  ))
                ) : (
                  <option value={0}>Таблица</option>
                )}
              </select>
            </label>
          )}
          <form
            onSubmit={(event) => {
              event.preventDefault();
              void submit();
            }}
          >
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
            {gauge && (
              <small>
                Шкала на дашборде будет от 0 до 100. Границы можно изменить в редакторе.
              </small>
            )}
            {publish && !hasNumber && (
              <span role="alert">Для оповещения нужна числовая колонка.</span>
            )}
            {publish && hasNumber && !created && (
              <small>
                Создадим и опубликуем отдельный личный дашборд с выбранной панелью. Затем настройте
                правило оповещения.
              </small>
            )}
            {(created?.error || error) && (
              <span role="alert">
                {created?.error} {error}
              </span>
            )}
            <div className={css.tools}>
              {created ? (
                <span role="status">
                  <CreatedLink target={target} created={created} />
                </span>
              ) : (
                <button type="submit" disabled={busy || !ready}>
                  {busy ? 'Создаём…' : publish ? 'Создать и опубликовать' : 'Создать'}
                </button>
              )}
              <button type="button" disabled={busy} onClick={() => dialog.current?.close()}>
                {created ? 'Закрыть' : 'Отмена'}
              </button>
            </div>
          </form>
        </div>
      </dialog>
    </>
  );
}
