import { skipToken, useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw, Inbox } from 'lucide-react';
import { useLayoutEffect, useRef, useState, type ComponentProps } from 'react';
import { useLocation } from 'react-router';
import { loadLive, readReport } from '../../../entities/report';
import { can, useSession, useSessionState } from '../../../entities/session';
import type { ParameterDraft } from '../../../features/report-parameters';
import type { readError } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import { liveContext, type ShowAction } from '../model/filters';
import { intervals, schedule } from '../model/refresh';
import { checkFrame, Frame, resultPath } from './Frame';
import { Receive } from './Receive';
import styles from './Report.module.css';

type Props = ComponentProps<typeof Receive> & {
  ttl: number;
  onDisabled: () => void;
  showAction: ShowAction;
  initialInterval?: number;
};
type Failure = Error &
  Partial<Pick<ReturnType<typeof readError>, 'status' | 'fields' | 'requestId' | 'retryAfter'>> & {
    code?: string;
  };
type LiveState = {
  interval: number;
  input?: ParameterDraft;
  applied?: string;
  pending?: boolean;
  wait?: string;
  frame?: ReturnType<typeof resultPath>;
  finished?: number;
  error?: Failure;
  until?: number;
};

export function Live({
  form,
  selected,
  outputs,
  revision,
  ttl,
  onDisabled,
  showAction,
  initialInterval = 0,
}: Props) {
  const { node_id: node, title } = selected;
  const { reportId: id, onUnavailable } = form;
  const { version } = useSessionState();
  const full = can(useSession(), 'edit_reports');
  const { key } = useLocation();
  const client = useQueryClient();
  const dashboard = ['dashboard-live', version, id, node];
  const queryKey = [...dashboard, key, revision];
  const retryKey = ['live-retry', version, id, node];
  // При проверке сессии экран размонтируется. После возврата продолжать можно только GET.
  const { data: state = { interval: 0 } } = useQuery<LiveState>({
    queryKey,
    queryFn: skipToken,
    initialData: () => {
      const limit = client.getQueryData<LiveState>(retryKey);
      return limit?.until && limit.until > Date.now() ? limit : { interval: initialInterval };
    },
  });
  const { applied, pending, frame, finished, interval, error, until } = state;
  const active = useRef<AbortController | null>(null);
  const [draft, setDraft] = useState<string | null>();
  function save(changes: Partial<LiveState>) {
    client.setQueryData<LiveState>(queryKey, (prev) => prev && { ...prev, ...changes });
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
      error,
      until,
    };
    if (!until) return save(stopped);
    // Лимит относится к выходу, включая уже открытые записи истории браузера.
    client.setQueryData(retryKey, { interval: 0, until, error });
    client.setQueriesData<LiveState>(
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
        applied: json,
        pending: true,
        wait: undefined,
        frame: undefined,
        error: undefined,
        finished: undefined,
      });
    try {
      const result = await loadLive(
        id,
        node,
        json,
        signal,
        (token, url) => {
          if (!signal.aborted)
            save({
              wait: token,
              frame: url ? resultPath(url, location.origin, id, node, true) : undefined,
            });
        },
        wait,
      );
      if (signal.aborted) return;
      save({
        pending: false,
        wait: undefined,
        finished: Date.now(),
        frame: result.result_url
          ? resultPath(result.result_url, location.origin, id, node, false)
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
    if (previous.some(([entry]) => entry.at(-1) !== revision))
      return onUnavailable(new Error('Отчёт изменился. Обновите отчёт.'));
    if (pending && applied) {
      if (state.wait) void start(applied, state.wait);
      else fail(new Error('Запрос прерван. Обновите данные.'));
    } else if (!applied && draft && !state.input) {
      if (until) save({ applied: draft });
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
    if (!finished || !applied || draft !== applied) return;
    return schedule(finished, interval, ttl, () => {
      if (!document.hidden && !active.current) void start(applied);
    });
  }, [finished, interval, ttl, applied, draft]);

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
  }, [frame, pending, check.error, check.data, check.isFetchedAfterMount, check.isFetching]);
  const visible = check.isFetchedAfterMount && !check.isFetching && !!check.data;
  const editable = form.fields.length > 0 || form.presets;
  return (
    <section className={styles.history} aria-label="Живой отчёт">
      <Receive
        selected={selected}
        outputs={outputs}
        revision={revision}
        form={{
          ...form,
          initial: state.input ?? form.initial,
          remember: (input) => save({ input }),
          errors: error?.fields,
          errorsFor: applied,
          onSnapshot: setDraft,
          locked: !!until || (pending && draft === applied),
          onApply: (json) => void start(json),
        }}
      />
      <button
        className={!editable ? styles.primary : undefined}
        type="button"
        disabled={!applied || pending || !!until}
        onClick={() => applied && void start(applied)}
      >
        <RefreshCw size={15} aria-hidden />
        Обновить
      </button>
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
      {applied && draft !== applied && <span role="status">Изменения не применены.</span>}
      {error && (
        <p role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
          {error.requestId && <RequestId requestId={error.requestId} />}
        </p>
      )}
      {(pending || (frame && !visible)) && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Обновляем данные…
        </p>
      )}
      {finished && !frame && (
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
            title={title + ' · ' + (pending ? 'Прежние данные' : 'Сейчас')}
            id={id}
            node={node}
            onUnavailable={onUnavailable}
            onAction={async (action, signal) => {
              if (action.action === 'open_report') return showAction(action);
              if (!applied) throw new Error('Обновите данные.');
              const context = await liveContext(id, node, frame, applied, signal);
              if (!signal.aborted) showAction(action, context, interval);
            }}
            visible={visible}
            onLoad={() => void check.refetch()}
          />
        </>
      )}
    </section>
  );
}
