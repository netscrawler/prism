import { skipToken, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronRight, CircleAlert, LoaderCircle, PauseCircle } from 'lucide-react';
import { useEffect, useId, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Link, useLocation, useNavigate } from 'react-router';
import { AccessSummary, ReportActions, readReport, selectOutput } from '../../../entities/report';
import { runDate } from '../../../entities/run';
import { displayedPeriod, type ParameterDraft } from '../../../features/report-parameters';
import { can, useSession, useSessionState } from '../../../entities/session';
import { recordHomeVisit } from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import type { ShowAction } from '../model/filters';
import { OutputView } from './OutputView';
import { History } from './History';
import styles from './Report.module.css';

type Transfer = Partial<ParameterDraft> & { interval?: number; filter: boolean };

export function Report({
  id,
  visited,
  node,
  runId,
  trail,
}: {
  id: string;
  visited: RefObject<boolean>;
  node?: string;
  runId?: string;
  trail: HTMLSpanElement | null;
}) {
  const { state: location, key } = useLocation();
  const navigate = useNavigate();
  const { state, version, clearFailure } = useSessionState();
  const me = useSession();
  const full = can(me, 'edit_reports');
  const path = '/api/v1/reports/' + id;
  const failure = state.failure?.path;
  const denied =
    failure === path ||
    failure === path + '/view-status' ||
    failure === path + '/runs' ||
    failure?.startsWith(path + '/dashboards/') ||
    failure?.startsWith(path + '/outputs/');
  const queries = useQueryClient();
  const failureKey = ['report-unavailable', version, id, key];
  type Unavailable = Error & { requestId?: string };
  const { data: unavailable } = useQuery<Unavailable | null>({
    queryKey: failureKey,
    queryFn: skipToken,
    initialData: null,
  });
  function setUnavailable(error?: Unavailable) {
    queries.setQueryData(failureKey, error ?? null);
  }
  const { data, error, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['report', version, id, key],
    queryFn: ({ signal }) => readReport(id, full, signal),
    retry: false,
    enabled: !denied && !unavailable,
    gcTime: 0,
  });
  usePageError(unavailable ?? error, denied);
  const contextKey = location?.contextKey ?? key;
  const entry = ['report-parameters', version, id, contextKey, data?.revision];
  const { data: remembered } = useQuery<ParameterDraft>({ queryKey: entry, queryFn: skipToken });
  useLayoutEffect(() => {
    if (error && 'status' in error && (error.status === 404 || error.status === 403))
      setUnavailable(error);
  }, [error]);
  useLayoutEffect(() => {
    if (!unavailable && !denied) return;
    queries.removeQueries({ queryKey: ['report-parameters', version, id] });
    queries.removeQueries({ queryKey: ['report', version, id] });
    queries.removeQueries({ queryKey: ['dashboard-live', version, id] });
    queries.removeQueries({ queryKey: ['dashboard-history', version, id] });
    queries.removeQueries({ queryKey: ['dashboard-version', version, id] });
  }, [unavailable, denied, queries, version, id]);
  const selected = data && selectOutput(data.outputs, node, location?.file);
  const selectedLink = useRef<HTMLAnchorElement>(null);
  const missing = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    if (location?.focusOutput && isFetchedAfterMount)
      (selectedLink.current ?? missing.current)?.focus();
  }, [location, isFetchedAfterMount]);
  const canReceive = !!(data?.actions.use && data.active && !data.archived);
  const dashboard = selected?.dashboard
    ? linkTo('/reports/:id/dashboards/:node', { id, node: selected.node_id })
    : undefined;
  const history = !!(runId || (dashboard && location?.historyOnly));
  const [latestRun, setLatestRun] = useState<string>();
  const historyRun = history && (runId ?? latestRun);
  const live = dashboard && canReceive ? data?.liveTtl : undefined;
  const actionKey = useId();
  const { data: transfer } = useQuery<Transfer>({
    queryKey: ['report-parameters', version, id, 'action', location?.actionKey],
    queryFn: skipToken,
  });
  const opened = isFetchedAfterMount && data && !error && !denied && !unavailable;
  const visit =
    opened &&
    !data.archived &&
    selected &&
    (!node || data.actions.view) &&
    !runId &&
    !location?.disabled &&
    !location?.file &&
    !transfer?.filter;
  useEffect(() => {
    if (!visit || visited.current) return;
    visited.current = true;
    void recordHomeVisit({ body: { report_id: id, node_id: node } }).then(({ response }) => {
      if (response?.ok) return queries.invalidateQueries({ queryKey: ['home', version] });
    });
  }, [visit, visited, id, node, queries, version]);
  const historyState = { fromCatalog: location?.fromCatalog, historyOnly: true };
  function disabled() {
    if (selected)
      void navigate(linkTo('/reports/:id/dashboards/:node', { id, node: selected.node_id }), {
        replace: true,
        state: { ...historyState, disabled: true },
      });
  }
  const showAction: ShowAction = (action, context, interval) => {
    const filter = action.action === 'filter';
    const target = filter ? id : action.report_id;
    const path = filter ? live && dashboard : linkTo('/reports/:id', { id: target });
    if (!path) return disabled();
    const params = filter ? { ...context?.params, ...action.params } : action.params;
    const period = filter && context?.period;
    const seed: Transfer = {
      filter,
      interval,
      draft: period ? displayedPeriod(period, me.report_timezone) : undefined,
      values: Object.fromEntries(
        Object.entries(params).map(([name, value]) => [name, String(value ?? '')]),
      ),
    };
    queries.setQueryData(['report-parameters', version, target, 'action', actionKey], seed);
    void navigate(path, {
      replace: filter,
      state: { actionKey, fromCatalog: filter && location?.fromCatalog },
    });
  };
  const changed = location?.sourceRevision && location.sourceRevision !== data?.revision;
  const form = data && {
    initial: remembered ?? (changed || (transfer?.filter && !live) ? undefined : transfer),
    remember: (input: ParameterDraft) => {
      queries.setQueryData(entry, input);
    },
    onUnavailable: setUnavailable,
    reportId: id,
    zone: me.report_timezone,
    fields: data.parameters,
    presets: data.presets,
    defaultPeriod: data.defaultPeriod,
  };
  return (
    <div className={styles.report}>
      <ReportActions
        id={opened && full && data.actions.edit ? id : undefined}
        archived={data?.archived}
        manage={data?.actions.manage}
        details={
          data &&
          'updatedAt' in data && (
            <>
              <p>
                <strong>{data.title}</strong> · <code>{data.name}</code>
              </p>
              <dl>
                <dt>Состояние</dt>
                <dd>{data.archived ? 'В архиве' : data.active ? 'Активен' : 'Выключен'}</dd>
                <dt>Изменён</dt>
                <dd>
                  <time dateTime={data.updatedAt}>{runDate(data.updatedAt)}</time>
                </dd>
                <dt>Доступ</dt>
                <dd>
                  {data.publicView && <div>Просмотр доступен всем пользователям.</div>}
                  <AccessSummary report={data} />
                </dd>
              </dl>
            </>
          )
        }
      />
      {unavailable ? (
        <>
          <p role="alert">{unavailable.message}</p>
          <button type="button" onClick={() => setUnavailable(undefined)}>
            Обновить отчёт
          </button>
        </>
      ) : denied ? (
        <button type="button" onClick={() => clearFailure(failure ?? path)}>
          Повторить
        </button>
      ) : error ? (
        <>
          <p role="alert">
            <CircleAlert size={15} aria-hidden /> {error.message}
          </p>
          <button type="button" onClick={() => void refetch()}>
            Повторить
          </button>
        </>
      ) : !data || !isFetchedAfterMount ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем отчёт…
        </p>
      ) : (
        <>
          {trail &&
            createPortal(
              <>
                <span className={styles.parent}>
                  Отчёты <ChevronRight size={13} aria-hidden />
                </span>{' '}
                {data.title}
              </>,
              trail,
            )}
          <header>
            <h2>{data.title}</h2>
            <code>{data.name}</code>
          </header>
          {!data.actions.edit && (
            <details>
              <summary>Ваш доступ</summary>
              <AccessSummary report={data} />
            </details>
          )}
          <nav className={styles.outputs} aria-label="Выходы отчёта">
            {data.outputs.map((output) => (
              <Link
                key={output.node_id}
                ref={output === selected ? selectedLink : undefined}
                replace
                to={
                  !output.dashboard
                    ? linkTo('/reports/:id', { id })
                    : historyRun && output !== selected
                      ? linkTo('/reports/:id/dashboards/:node/versions/:runId', {
                          id,
                          node: output.node_id,
                          runId: historyRun,
                        })
                      : linkTo('/reports/:id/dashboards/:node', { id, node: output.node_id })
                }
                state={{
                  focusOutput: true,
                  historyOnly: history,
                  sourceRevision: history ? undefined : data.revision,
                  contextKey: history ? undefined : contextKey,
                  actionKey:
                    history || changed || !output.dashboard ? undefined : location?.actionKey,
                  fromLive: !!live && !history,
                  fromCatalog: location?.fromCatalog,
                  file: output.dashboard ? undefined : output.node_id,
                }}
                onClick={
                  output === selected && (node || !output.dashboard)
                    ? (event) => event.preventDefault()
                    : undefined
                }
                aria-current={output === selected ? 'page' : undefined}
              >
                <span>
                  {output.title} <code>{output.node_id}</code>
                </span>
                <small>{output.formats.join(', ').toUpperCase()}</small>
              </Link>
            ))}
          </nav>
          {dashboard && (
            <nav className={styles.modes} aria-label="Режим отчёта">
              <Link
                to={dashboard}
                replace
                state={{ fromCatalog: location?.fromCatalog }}
                onClick={!history ? (event) => event.preventDefault() : undefined}
                aria-current={!history ? 'page' : undefined}
              >
                {live ? 'Сейчас' : 'Просмотр'}
              </Link>
              <Link
                to={dashboard}
                replace
                state={historyState}
                aria-current={history ? 'page' : undefined}
              >
                Готовые отчёты
              </Link>
            </nav>
          )}
          {location?.historyOnly && !dashboard && (
            <p role="status">У этого выхода нет истории HTML. Открыт текущий просмотр.</p>
          )}
          {changed && <p role="status">Описание отчёта изменилось. Проверьте новые параметры.</p>}
          {(location?.fromLive || transfer?.filter) && !live && !history && (
            <p role="status">Для этого выхода нет живого режима. Открыт текущий просмотр.</p>
          )}
          {location?.disabled && history && (
            <p role="status">
              <PauseCircle size={15} aria-hidden /> Живой режим выключен. Открыта история.
            </p>
          )}
          {!selected ? (
            <p role="alert" ref={missing} tabIndex={-1}>
              <CircleAlert size={15} aria-hidden /> Выбранный выход недоступен.
            </p>
          ) : !history && form ? (
            <OutputView
              key={key + ':' + data.revision + ':' + selected.node_id}
              form={form}
              selected={selected}
              outputs={data.outputs}
              revision={data.revision}
              ttl={live}
              canReceive={canReceive}
              showAction={showAction}
              initialInterval={changed || location?.fromLive ? undefined : transfer?.interval}
              onDisabled={disabled}
            />
          ) : selected.dashboard ? (
            <History
              id={id}
              node={selected.node_id}
              title={selected.title}
              runId={runId}
              receive={
                form && canReceive
                  ? { form, selected, outputs: data.outputs, revision: data.revision }
                  : undefined
              }
              onSelectRun={setLatestRun}
              showAction={showAction}
              onUnavailable={setUnavailable}
            />
          ) : null}
        </>
      )}
    </div>
  );
}
