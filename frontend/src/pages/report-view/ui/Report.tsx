import { skipToken, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronRight, CircleAlert, LoaderCircle, PauseCircle } from 'lucide-react';
import { useEffect, useId, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Link, useLocation, useNavigate } from 'react-router';
import {
  AccessSummary,
  ReportActions,
  reportActionKey,
  reportDeliveryKey,
  readReport,
  selectOutput,
} from '../../../entities/report';
import { runDate } from '../../../entities/run';
import { displayedPeriod, type ParameterDraft } from '../../../features/report-parameters';
import { can, useSession, useSessionState } from '../../../entities/session';
import { recordHomeVisit } from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import type { DeliveryReturn } from '../model/delivery';
import type { ShowAction } from '../model/filters';
import { AppliedConditions, type Applied } from './AppliedConditions';
import { OutputView } from './OutputView';
import { History } from './History';
import styles from './Report.module.css';

type OutputCheck = 'pending' | 'failed' | { path: string; file?: string; revision: string };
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
  const { state: location, key, pathname } = useLocation();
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
  type Unavailable = { error: Error; closed: boolean };
  const { data: unavailable } = useQuery<Unavailable | null>({
    queryKey: failureKey,
    queryFn: skipToken,
    initialData: null,
  });
  function setUnavailable(error?: Error, closed = false) {
    queries.setQueryData(failureKey, error ? { error, closed } : null);
  }
  const { data, error, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['report', version, id, key],
    queryFn: ({ signal }) => readReport(id, full, signal),
    retry: false,
    enabled: !denied && !unavailable,
    gcTime: 0,
  });
  usePageError(unavailable?.error ?? error, denied);
  const contextKey = location?.contextKey ?? key;
  const entry = ['report-parameters', version, id, contextKey, data?.revision];
  const { data: remembered } = useQuery<Applied>({ queryKey: entry, queryFn: skipToken });
  useLayoutEffect(() => {
    if (error && 'status' in error && (error.status === 404 || error.status === 403))
      setUnavailable(error, true);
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
  const onlyOutput = data?.outputs.length === 1 ? selected : undefined;
  const outputInfo = onlyOutput && (
    <p>
      Выход {onlyOutput.title !== data?.title && onlyOutput.title} <code>{onlyOutput.node_id}</code>
      {' · '}
      {onlyOutput.formats.join(', ').toUpperCase()}
    </p>
  );
  const selectedLink = useRef<HTMLAnchorElement>(null);
  const missing = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    if (location?.focusOutput && isFetchedAfterMount)
      (selectedLink.current ?? missing.current)?.focus();
  }, [location, isFetchedAfterMount]);
  const canReceive = !!(data?.actions.use && data.active && !data.archived);
  const { data: delivery } = useQuery<DeliveryReturn>({
    queryKey: reportDeliveryKey(version, id, location?.deliveryKey),
    queryFn: skipToken,
  });
  const returned = canReceive && delivery?.revision === data?.revision ? delivery : undefined;
  const dashboard = selected?.dashboard
    ? linkTo('/reports/:id/dashboards/:node', { id, node: selected.node_id })
    : undefined;
  const versions = dashboard && dashboard + '/versions';
  const history = !!runId || pathname === versions;
  function outputPath(output: string) {
    const params = { id, node: output };
    if (!history) return linkTo('/reports/:id/dashboards/:node', params);
    return runId
      ? linkTo('/reports/:id/dashboards/:node/versions/:runId', { ...params, runId })
      : linkTo('/reports/:id/dashboards/:node/versions', params);
  }
  const live = dashboard && canReceive ? data?.liveTtl : undefined;
  const actionKey = useId();
  const { data: transfer } = useQuery<Transfer>({
    queryKey: reportActionKey(version, id, location?.actionKey),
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
  function disabled() {
    if (versions)
      void navigate(versions, {
        replace: true,
        state: { fromCatalog: location?.fromCatalog, disabled: true },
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
    queries.setQueryData(reportActionKey(version, target, actionKey), seed);
    void navigate(path, {
      replace: filter,
      state: { actionKey, fromCatalog: filter && location?.fromCatalog },
    });
  };
  const changed = location?.sourceRevision && location.sourceRevision !== data?.revision;
  const pending = useRef<AbortController | null>(null);
  const [check, setCheck] = useState<OutputCheck>();
  const reset = typeof check === 'object' ? check : undefined;
  const checkConditions = !history && remembered && (data?.presets || data?.parameters.length);
  useLayoutEffect(() => () => pending.current?.abort(), [version, id, key, denied, unavailable]);

  async function checkOutput(path: string, file?: string) {
    if (!data) return;
    setCheck('pending');
    pending.current?.abort();
    pending.current = new AbortController();
    const { signal } = pending.current;
    try {
      const current = await readReport(id, full, signal);
      if (signal.aborted) return;
      if (canReceive && (!current.actions.use || current.archived || !current.active)) {
        setCheck(undefined);
        return setUnavailable(new Error('Получение отчёта больше недоступно.'));
      }
      if (current.revision !== data.revision) {
        setCheck({ path, file, revision: current.revision });
      } else {
        void navigate(path, { state: outputState(file) });
      }
    } catch (reason) {
      if (signal.aborted) return;
      if (
        reason instanceof Error &&
        'status' in reason &&
        (reason.status === 403 || reason.status === 404)
      ) {
        setCheck(undefined);
        setUnavailable(reason, true);
      } else setCheck('failed');
    }
  }

  function outputState(file?: string, resetRevision?: string) {
    return {
      focusOutput: true,
      historyOnly: history && !!file,
      sourceRevision: history ? undefined : data?.revision,
      contextKey: history || resetRevision ? undefined : contextKey,
      actionKey: history || changed || resetRevision ? undefined : location?.actionKey,
      fromLive: !!live && !history,
      fromCatalog: location?.fromCatalog,
      file,
      checkedRevision: checkConditions ? (resetRevision ?? data?.revision) : undefined,
    };
  }
  const form = data && {
    initial: remembered?.input ?? returned?.input ?? (changed ? undefined : transfer),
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
          opened &&
          'updatedAt' in data && (
            <>
              <p>
                <strong>{data.title}</strong> · <code>{data.name}</code>
              </p>
              {outputInfo}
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
          <p role="alert">{unavailable.error.message}</p>
          {!unavailable.closed && (
            <button type="button" onClick={() => setUnavailable(undefined)}>
              Обновить отчёт
            </button>
          )}
        </>
      ) : denied ? (
        state.failure?.code === 'csrf_failed' && (
          <button type="button" onClick={() => clearFailure(failure ?? path)}>
            Повторить
          </button>
        )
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
          {location?.viewOnly && !data.actions.edit && (
            <p role="status">Открыли в режиме просмотра. Редактирование недоступно.</p>
          )}
          <header>
            <h2>{data.title}</h2>
            {history && <small>Текущие названия отчёта и выходов</small>}
            {!data.actions.edit && (
              <details>
                <summary>Об отчёте</summary>
                <p>
                  Имя <code>{data.name}</code>
                </p>
                {outputInfo}
                <strong>Ваш доступ</strong> · <AccessSummary report={data} />
              </details>
            )}
          </header>
          {!onlyOutput && (
            <nav className={styles.outputs} aria-label="Выходы отчёта">
              {data.outputs.map((output) => {
                const file = output.dashboard ? undefined : output.node_id;
                const to = !output.dashboard
                  ? linkTo('/reports/:id', { id })
                  : outputPath(output.node_id);
                return (
                  <Link
                    key={output.node_id}
                    ref={output === selected ? selectedLink : undefined}
                    replace={history}
                    to={to}
                    state={outputState(file)}
                    onClick={(event) => {
                      if (output === selected && (check || node || !output.dashboard)) {
                        pending.current?.abort();
                        setCheck(undefined);
                        return event.preventDefault();
                      }
                      if (!checkConditions) return;
                      if (
                        event.button !== 0 ||
                        event.ctrlKey ||
                        event.metaKey ||
                        event.altKey ||
                        event.shiftKey
                      )
                        return;
                      event.preventDefault();
                      void checkOutput(to, file);
                    }}
                    aria-current={output === selected ? 'page' : undefined}
                  >
                    <span>
                      {output.title} <code>{output.node_id}</code>
                    </span>
                    <small>{output.formats.join(', ').toUpperCase()}</small>
                  </Link>
                );
              })}
            </nav>
          )}
          {check === 'pending' && <span role="status">Проверяем условия…</span>}
          {check === 'failed' && (
            <p role="alert">Не удалось проверить условия. Выберите выход ещё раз.</p>
          )}
          {reset && remembered && (
            <Confirm
              title="Перейти без текущих условий?"
              action="Перейти со сбросом"
              onCancel={() => setCheck(undefined)}
              onConfirm={() =>
                void navigate(reset.path, { state: outputState(reset.file, reset.revision) })
              }
            >
              <p>
                Описание отчёта изменилось. При переходе эти условия заменятся значениями по
                умолчанию.
              </p>
              <p>
                <AppliedConditions applied={remembered} fields={data.parameters} />
              </p>
            </Confirm>
          )}
          {versions && dashboard && (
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
                to={history ? pathname : versions}
                replace
                state={{ fromCatalog: location?.fromCatalog }}
                aria-current={history ? 'page' : undefined}
              >
                Готовые отчёты
              </Link>
            </nav>
          )}
          {location?.historyOnly && !dashboard && (
            <p role="status">У этого выхода нет истории HTML. Открыт текущий просмотр.</p>
          )}
          {location?.deliveryKey && !returned && (
            <p role="status">Не удалось восстановить параметры отчёта. Выберите условия заново.</p>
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
          ) : location?.checkedRevision && location.checkedRevision !== data.revision ? (
            <p role="alert">Условия изменились. Вернитесь к предыдущему выходу.</p>
          ) : !history && form ? (
            <OutputView
              key={key + ':' + data.revision + ':' + selected.node_id}
              returned={returned}
              form={form}
              selected={selected}
              outputs={data.outputs}
              revision={data.revision}
              ttl={live}
              canReceive={canReceive}
              showAction={showAction}
              initialInterval={changed || location?.fromLive ? undefined : transfer?.interval}
              switching={check === 'pending' || !!reset}
              onApplied={(applied) => queries.setQueryData(entry, applied)}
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
                  ? { form, returned, selected, outputs: data.outputs, revision: data.revision }
                  : undefined
              }
              showAction={showAction}
              onUnavailable={setUnavailable}
            />
          ) : null}
        </>
      )}
    </div>
  );
}
