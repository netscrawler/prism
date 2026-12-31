import { skipToken, useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw, Inbox } from 'lucide-react';
import { useLayoutEffect, useRef, useState, type ComponentProps } from 'react';
import { useLocation } from 'react-router';
import { loadView, readReport } from '../../../entities/report';
import { runDate } from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import {
  Parameters,
  parameterDraft,
  type ParameterDraft,
} from '../../../features/report-parameters';
import type { readError } from '../../../shared/api';
import { liveContext, type ShowAction } from '../model/filters';
import { intervals, schedule } from '../model/refresh';
import { checkFrame, Frame, resultPath } from './Frame';
import { useVersionFile } from './useVersionFile';
import { Receive } from './Receive';
import { AppliedConditions, type Applied } from './AppliedConditions';
import styles from './Report.module.css';

type Props = ComponentProps<typeof Receive> & {
  ttl?: number;
  canReceive: boolean;
  onDisabled: () => void;
  onApplied: (applied: Applied) => void;
  switching: boolean;
  showAction: ShowAction;
  initialInterval?: number;
};
type Failure = Error &
  Partial<Pick<ReturnType<typeof readError>, 'status' | 'fields' | 'requestId' | 'retryAfter'>> & {
    code?: string;
  };
type ViewState = {
  interval: number;
  input?: ParameterDraft;
  applied?: Applied;
  pending?: boolean;
  wait?: string;
  frame?: ReturnType<typeof resultPath>;
  finished?: number;
  lastSuccess?: string;
  result?: Awaited<ReturnType<typeof loadView>>;
  error?: Failure;
  until?: number;
};

export function OutputView({
  form,
  selected,
  outputs,
  revision,
  ttl,
  canReceive,
  onDisabled,
  onApplied,
  switching,
  showAction,
  returned,
  initialInterval = 0,
}: Props) {
  const { node_id: node, title } = selected;
  const { reportId: id, onUnavailable } = form;
  const { version } = useSessionState();
  const full = can(useSession(), 'edit_reports');
  const { key } = useLocation();
  const client = useQueryClient();
  const dashboard = ['dashboard-live', version, id, node];
  const viewKey = (ttl ? 'live:' : 'output:') + revision;
  const queryKey = [...dashboard, key, viewKey];
  const retryKey = ['live-retry', version, id, node];
  // При проверке сессии экран размонтируется. После возврата продолжать можно только GET.
  const { data: state = { interval: 0 } } = useQuery<ViewState>({
    queryKey,
    queryFn: skipToken,
    initialData: () => {
      const limit = client.getQueryData<ViewState>(retryKey);
      return limit?.until && limit.until > Date.now() ? limit : { interval: initialInterval };
    },
  });
  useLayoutEffect(() => {
    if (state.applied) onApplied(state.applied);
  }, [state.applied]);
  const applied = state.applied?.json;
  const { pending, frame, finished, interval, error, until, result } = state;
  const active = useRef<AbortController | null>(null);
  const [draft, setDraft] = useState<string | null>();
  function currentInput() {
    // Enter может прийти до перерисовки после последней правки.
    return client.getQueryData<ViewState>(queryKey)?.input ?? parameterDraft(form, form.initial);
  }
  function snapshot(json: string) {
    return { json, input: currentInput() };
  }
  function save(changes: Partial<ViewState>) {
    client.setQueryData<ViewState>(queryKey, (prev) => prev && { ...prev, ...changes });
  }
  function fail(error: Failure) {
    active.current?.abort();
    active.current = null;
    if (error.status === 403 || error.status === 404) return onUnavailable(error);
    if (error.code === 'view_revision_changed')
      return onUnavailable(
        Object.assign(new Error('Отчёт изменился. Обновите отчёт.'), {
          requestId: error.requestId,
        }),
      );
    if (error.status === 409 && error.code === 'live_disabled') return onDisabled();
    const seconds = Number(error.retryAfter);
    const until =
      error.status === 429 && Number.isSafeInteger(seconds) && seconds > 0
        ? Date.now() + seconds * 1000
        : undefined;
    const stopped = {
      pending: false,
      frame: undefined,
      wait: undefined,
      finished: undefined,
      result: undefined,
      error,
      until,
    };
    if (!until) return save(stopped);
    // Лимит относится к выходу, включая уже открытые записи истории браузера.
    client.setQueryData(retryKey, { interval: 0, until, error });
    client.setQueriesData<ViewState>(
      { queryKey: dashboard },
      (prev) => prev && { ...prev, ...stopped },
    );
  }
  async function start(json: string, wait?: string) {
    active.current?.abort();
    active.current = new AbortController();
    const { signal } = active.current;
    if (!wait)
      save({
        ...(applied !== json && { applied: snapshot(json), lastSuccess: undefined }),
        pending: true,
        wait: undefined,
        frame: undefined,
        error: undefined,
        finished: undefined,
        result: undefined,
      });
    try {
      const result = await loadView(
        id,
        node,
        json,
        signal,
        (token, url) => {
          if (!signal.aborted)
            save({
              wait: token,
              frame: url
                ? resultPath(url, location.origin, id, node, ttl ? 'pending' : 'output')
                : undefined,
            });
        },
        wait,
        ttl ? undefined : revision,
      );
      if (signal.aborted) return;
      if (result.status === 'ready' && result.revision !== revision && canReceive)
        return fail(Object.assign(new Error(), { code: 'view_revision_changed' }));
      const finished = Date.now();
      save({
        pending: false,
        wait: undefined,
        finished,
        ...(result.status === 'ready' &&
          !('result_url' in result) && {
            lastSuccess: new Date(finished).toISOString(),
          }),
        result,
        frame:
          'result_url' in result
            ? resultPath(result.result_url, location.origin, id, node, ttl ? 'live' : 'output')
            : undefined,
      });
      active.current = null;
    } catch (reason) {
      if (signal.aborted) return;
      const failure: Failure =
        reason instanceof Error ? reason : new Error('Не удалось получить данные.');
      if (failure.status === 404) {
        try {
          await readReport(id, full, signal);
          if (!signal.aborted) fail(new Error('Результат недоступен. Обновите данные.'));
        } catch (e) {
          if (!signal.aborted) fail(e as Failure);
        }
      } else fail(failure);
    }
  }
  useLayoutEffect(
    () => () => {
      active.current?.abort();
    },
    [],
  );
  const opened = useRef(false);
  useLayoutEffect(() => {
    if (draft === undefined || opened.current) return;
    opened.current = true;
    const previous = client.getQueriesData({
      queryKey: [...dashboard, key],
    });
    if (previous.some(([entry]) => entry.at(-1) !== viewKey))
      return onUnavailable(new Error('Отчёт изменился. Обновите отчёт.'));
    if (pending && applied) {
      if (state.wait) void start(applied, state.wait);
      else fail(new Error('Запрос прерван. Обновите данные.'));
    } else if (!applied && draft && !state.input) {
      if (until) save({ applied: snapshot(draft) });
      else void start(draft);
    }
  }, [draft]);
  useLayoutEffect(() => {
    if (until) {
      const timer = setTimeout(() => save({ until: undefined }), Math.max(0, until - Date.now()));
      return () => clearTimeout(timer);
    }
  }, [until]);
  useLayoutEffect(() => {
    if (switching || !ttl || !finished || !applied || draft !== applied) return;
    return schedule(finished, interval, ttl, () => {
      if (!document.hidden && !active.current) void start(applied);
    });
  }, [switching, finished, interval, ttl, applied, draft]);

  const check = useQuery({
    queryKey: ['dashboard-version', version, id, node, key, frame?.src, finished],
    gcTime: 0,
    retry: false,
    enabled: false,
    queryFn: ({ signal }) => (frame ? checkFrame(id, node, frame, full, signal) : false),
  });
  useLayoutEffect(() => {
    if (!frame || !check.isFetchedAfterMount || check.isFetching) return;
    if (
      pending &&
      (check.data === false ||
        (check.error && 'status' in check.error && check.error.status === 410))
    ) {
      save({ frame: undefined });
    } else if (check.error) fail(check.error);
    else if (!check.data) fail(new Error('Результат недоступен. Обновите данные.'));
    else if (finished && !pending) save({ lastSuccess: new Date(finished).toISOString() });
  }, [frame, pending, check.error, check.data, check.isFetchedAfterMount, check.isFetching]);
  const visible = check.isFetchedAfterMount && !check.isFetching && !!check.data;
  const editable = form.fields.length > 0 || form.presets;
  const parameters = {
    ...form,
    initial: state.input ?? state.applied?.input ?? form.initial,
    remember: (input: ParameterDraft) => save({ input }),
    errors: error?.fields,
    errorsFor: applied,
    onSnapshot: setDraft,
    locked: !!until || (pending && draft === applied),
    onApply: (json: string) => {
      void start(json);
    },
  };
  const readyFile = useVersionFile({
    id,
    node,
    run: visible && frame?.kind === 'versions' ? frame.resultId : undefined,
    onUnavailable,
    standalone: !canReceive,
  });
  const waiting = pending || (frame && !visible);
  const previous = result?.status === 'ready' && result.revision !== revision;
  return (
    <section
      inert={switching}
      className={styles.history}
      aria-label={ttl ? 'Живой отчёт' : 'Просмотр отчёта'}
    >
      {canReceive ? (
        <Receive
          returned={returned}
          applied={state.applied}
          viewBlocked={
            error && applied
              ? 'Сначала повторите просмотр.'
              : waiting || until
                ? 'Дождитесь обновления данных.'
                : undefined
          }
          readyFile={readyFile}
          selected={selected}
          outputs={outputs}
          revision={revision}
          form={parameters}
        />
      ) : (
        <>
          <Parameters {...parameters} reportId={undefined} />
          {readyFile?.button}
          {readyFile?.error}
        </>
      )}
      <button
        className={!editable ? styles.primary : undefined}
        type="button"
        disabled={!applied || pending || !!until}
        onClick={() => applied && void start(applied)}
      >
        <RefreshCw size={15} aria-hidden />
        {error?.code === 'view_superseded' ? 'Повторить просмотр' : 'Обновить'}
      </button>
      {ttl && (
        <>
          <label>
            Автообновление{' '}
            <select value={interval} onChange={(e) => save({ interval: Number(e.target.value) })}>
              <option value="0">Выкл.</option>
              {intervals.map((i) => (
                <option key={i} value={i}>
                  {i} мин
                </option>
              ))}
            </select>
          </label>
          <span className={styles.caption}>Сервер может вернуть данные из кеша ({ttl} мин).</span>
        </>
      )}
      {state.applied && draft !== applied && (
        <span role="status">
          Изменения не применены.
          {error?.code !== 'view_superseded' && (
            <AppliedConditions applied={state.applied} fields={[]} />
          )}
        </span>
      )}
      {error && (
        <p role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
          {error.code === 'view_superseded' && state.applied && (
            <>
              {' '}
              Повторите просмотр с прежними условиями этой вкладки.
              <AppliedConditions applied={state.applied} fields={form.fields} />
            </>
          )}
        </p>
      )}
      {waiting && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Обновляем данные…
        </p>
      )}
      {result?.status === 'unavailable' && (
        <p role="status">
          <Inbox size={15} aria-hidden /> Готовый результат недоступен.{' '}
          {selected.dashboard
            ? 'Откройте историю или обновите данные позже.'
            : 'Обновите данные позже или вернитесь к каталогу.'}
        </p>
      )}
      {result?.status === 'ready' && (!frame || visible) && (
        <div className={styles.caption}>
          {previous && <strong>Предыдущая версия</strong>}
          {frame?.kind === 'versions' && !previous && <strong>Сохранённая версия</strong>}
          <span>
            Сформировано{' '}
            <time dateTime={result.generated_at}>{runDate(result.generated_at, form.zone)}</time>
          </span>
          {result.cached && <span>Из кеша</span>}
        </div>
      )}
      {ttl && state.lastSuccess && (
        <span className={styles.caption}>
          Последний успешный запрос{' '}
          <time dateTime={state.lastSuccess}>{runDate(state.lastSuccess, form.zone)}</time>
        </span>
      )}
      {result && 'no_data' in result && (
        <p role="status">
          <Inbox size={15} aria-hidden /> Нет данных
        </p>
      )}
      {frame && (
        <>
          {pending && (
            <strong>{frame.kind === 'versions' ? 'Последняя версия' : 'Прежний результат'}</strong>
          )}
          <Frame
            key={frame.src + ':' + finished}
            src={frame.src}
            adjustable={frame.kind !== 'versions'}
            title={
              title + ' · ' + (pending || previous ? 'Прежние данные' : ttl ? 'Сейчас' : 'Просмотр')
            }
            id={id}
            node={node}
            onUnavailable={onUnavailable}
            onAction={
              previous
                ? undefined
                : async (action, signal) => {
                    if (action.action === 'open_report') return showAction(action);
                    if (!selected.dashboard) throw new Error('Для фильтра нужен живой режим.');
                    if (!applied) throw new Error('Обновите данные.');
                    const context = await liveContext(id, node, frame, applied, signal);
                    if (!signal.aborted) showAction(action, context, interval);
                  }
            }
            visible={visible && !switching}
            onLoad={() => void check.refetch()}
          />
        </>
      )}
    </section>
  );
}
