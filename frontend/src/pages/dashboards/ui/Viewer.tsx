import {
  useOptions,
  expand,
  hasRepeat,
  panelTitle,
  changeFilter,
  validFilters,
  type Values,
  panelActionKey,
} from '../../../features/dashboard-filters';
import { Menu, Tabs } from '@mantine/core';
import { useFullscreen, useHotkeys, useMediaQuery } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  Bell,
  ChevronRight,
  Ellipsis,
  Maximize,
  Minimize,
  RefreshCw,
  Tv,
} from 'lucide-react';
import { useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, Navigate, useNavigate, useLocation, useSearchParams } from 'react-router';
import { can, useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import {
  readError,
  viewDashboard,
  type DashboardItems,
  type DashboardAction,
  type ViewDashboardResponse,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { reportActionKey, reportMenu } from '../../../entities/report';
import { exploration, externalLink, filterValues, mappedValues } from '../model/click';
import { linkTo, usePageError } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import { Failure } from '../../../shared/ui/Failure';
import { StaticPanel } from '../../../shared/ui/StaticPanel';
import { Visualization } from '../../../shared/ui/Visualization';
import { usePanels } from '../api/usePanels';
import { keysOf, gridRows, type Device } from '../model/grid';
import { excludedFilters, panelNames } from '../model/filters';
import { GridRows } from './GridRows';
import { DownloadData } from './DownloadData';
import { Filters, useFilterDraft } from './Filters';
import css from './Viewer.module.css';

export function Viewer({ id, trail }: { id: string; trail: HTMLSpanElement | null }) {
  const { state } = useLocation();
  const [params, setParams] = useSearchParams();
  const raw = params.get('filters');
  const values = useMemo((): unknown => {
    try {
      return raw === null ? {} : JSON.parse(raw);
    } catch {
      return null;
    }
  }, [raw]);
  const [rejected, setRejected] = useState<Values>();
  function apply(next: Values) {
    const search = new URLSearchParams(params);
    if (Object.keys(next).length) search.set('filters', JSON.stringify(next));
    else search.delete('filters');
    setParams(search, { state });
  }
  const client = useQueryClient();
  const { version, state: session, clearFailure } = useSessionState();
  const path = '/api/v1/dashboards/' + id + '/view';
  const denied = session.failure?.path === path;
  const queryKey = ['dashboard', version, id];
  const { data, error, refetch, isFetching } = useSourceQuery(queryKey, !denied, async (signal) => {
    const result = await viewDashboard({ path: { id }, body: { panels: [] }, signal });
    if (!result.data) throw readError(result);
    return result.data;
  });
  usePageError(error, denied);
  // Снимок нужен только на время перепроверки сессии. После отказа повтор начинается с нуля.
  useLayoutEffect(() => {
    if (denied || error || (data && !isFetching))
      client.removeQueries({ queryKey: ['dashboard-selection'] });
  }, [client, denied, error, data, isFetching]);
  const back = (
    <Link to="/dashboards" state={state}>
      <ArrowLeft size={15} aria-hidden />К дашбордам
    </Link>
  );
  if (denied || error || !data || isFetching)
    return (
      <>
        <ActionBar>{back}</ActionBar>
        {denied ? (
          <button onClick={() => clearFailure(path)}>Повторить загрузку</button>
        ) : error ? (
          <Failure error={error} retry={() => refetch()} />
        ) : (
          <p role="status">Загружаем дашборд…</p>
        )}
      </>
    );
  if (state?.dashboardParams) {
    const next = filterValues(data.filters ?? [], state.dashboardParams);
    return (
      <Navigate replace to={'?' + new URLSearchParams({ filters: JSON.stringify(next ?? null) })} />
    );
  }
  if (!validFilters(data.filters ?? [], values) || rejected === values)
    return (
      <>
        <ActionBar>{back}</ActionBar>
        <p role="alert">Фильтры не подходят для этой публикации.</p>
        <button onClick={() => apply({})}>Сбросить фильтры</button>
      </>
    );
  return (
    <>
      {trail &&
        createPortal(
          <>
            <span className={css.parent}>
              Дашборды <ChevronRight size={13} aria-hidden />
            </span>{' '}
            {data.name}
          </>,
          trail,
        )}
      <Board
        key={JSON.stringify([...queryKey, data.version, params.get('panel')])}
        target={params.get('panel') ?? ''}
        id={id}
        result={data}
        values={values}
        apply={apply}
        back={back}
        restart={(failure) => {
          if (failure && 'status' in failure && failure.status === 422) setRejected(values);
          else if (failure) client.setQueryData(queryKey, failure);
          else void refetch();
        }}
      />
    </>
  );
}

type Selection = {
  draft: Values;
  tv: boolean;
  tab: string | null;
  groups: Map<string, boolean>;
  intervals: Map<string, number>;
  panels: ReturnType<typeof usePanels>['panels'];
};

export function Board({
  id,
  target = '',
  result,
  values,
  apply,
  back,
  restart,
}: {
  id: string;
  target?: string;
  result: ViewDashboardResponse;
  values: Values;
  apply: (next: Values) => void;
  back: React.ReactNode;
  restart: (failure?: Error) => void;
}) {
  const { ref, toggle, fullscreen } = useFullscreen<HTMLElement>();
  const [unavailable, setUnavailable] = useState(false);
  const { name, filters = [] } = result;
  const { version, state } = useSessionState();
  const canCreateAlert =
    !!id && state.status === 'authenticated' && can(state.me, 'manage_delivery');
  const { pathname, key, search } = useLocation();
  const client = useQueryClient();
  const entry = ['dashboard-selection', version, pathname, key, search, result.version];
  const [saved] = useState(() => client.getQueryData<Selection>(entry));
  const form = useFilterDraft(id, result.version, filters, values, apply, restart, saved?.draft);
  const [tv, setTv] = useState(saved?.tv ?? false);
  const [tab, setTab] = useState(() => {
    const selected = result.tabs.find((t) =>
      saved
        ? t.id === saved.tab
        : t.items?.some(({ panel, group }) => panel === target || group?.panels.includes(target)),
    );
    return selected?.id ?? result.tabs[0]?.id ?? null;
  });
  const [groups, setGroups] = useState(() => saved?.groups ?? new Map<string, boolean>());
  const [intervals, setIntervals] = useState(() => saved?.intervals ?? new Map<string, number>());
  const repeated = hasRepeat(result);
  const options = useOptions(
    id,
    result.version,
    filters,
    values,
    restart,
    repeated,
    repeated ? intervals.get('') : undefined,
  );
  const list =
    options.ready && !options.isPlaceholderData && options.data?.version === result.version
      ? options.data.options
      : options.error
        ? {}
        : undefined;
  const panelName = useMemo(() => {
    const ids = [...keysOf(result.items), ...result.tabs.flatMap((tab) => keysOf(tab.items))];
    return panelNames(ids.map((id) => [id, panelTitle(result, id)]));
  }, [result]);
  const { items, tabs, instances, layout, responsive, labels, messages } = useMemo(
    () => expand(result, list, values, panelName),
    [result, list, values, panelName],
  );
  const targetKey =
    target && ([...instances].find(([, copy]) => copy.id === target)?.[0] ?? target);
  const focused = useRef(!!saved);
  function focusTarget(heading: HTMLHeadingElement | null) {
    if (!heading || focused.current) return;
    heading.focus();
    focused.current = true;
  }
  const { panels, observe, refresh } = usePanels(
    id,
    result.version,
    intervals,
    restart,
    values,
    instances,
    saved?.panels,
  );
  useBeforeSessionCheck(() =>
    client.setQueryData(entry, { draft: form.draft, tv, tab, groups, intervals, panels }),
  );
  const downloadPanel = useRef<(key: string) => void>(null);
  function heading(key: string) {
    return instances.get(key)?.label ?? panelName(key);
  }
  function autoRefresh(key = '') {
    return (
      <label>
        {!key && 'Автообновление '}
        <select
          aria-label={'Автообновление' + (key ? ' ' + heading(key) : '')}
          value={intervals.get(key) ?? (key ? -1 : 0)}
          onChange={(event) => {
            const next = new Map(intervals);
            const minutes = Number(event.target.value);
            if (minutes === -1) next.delete(key);
            else next.set(key, minutes);
            setIntervals(next);
          }}
        >
          {key && <option value="-1">Общий</option>}
          <option value="0">Выкл.</option>
          {[1, 5, 15, 30, 60].map((minutes) => (
            <option key={minutes} value={minutes}>
              {minutes} мин
            </option>
          ))}
        </select>
      </label>
    );
  }
  function controls(key = '') {
    if (tv) return null;
    const suffix = key ? ' ' + heading(key) : '';
    const refreshLabel = key ? 'Обновить' + suffix : 'Обновить текущие данные';
    return (
      <div className={css.controls}>
        {canCreateAlert && panels.get(key)?.result?.data && (
          <button
            aria-label={'Создать оповещение для панели' + suffix}
            title="Создать оповещение"
            onClick={() => {
              const params = new URLSearchParams({
                dashboard: id,
                panel: instances.get(key)?.id ?? key,
              });
              void navigate(linkTo('/alert-rules/new') + '?' + params);
            }}
          >
            <Bell size={15} aria-hidden />
          </button>
        )}
        {(key || !phone) && autoRefresh(key)}
        <button
          className={!key && !form.dirty ? css.save : undefined}
          aria-label={refreshLabel}
          title={refreshLabel}
          disabled={!!panels.get(key)?.loading}
          onClick={() => {
            if (!key && repeated) void options.refetch();
            refresh(key);
          }}
        >
          <RefreshCw size={15} aria-hidden />
          {!key && !phone && refreshLabel}
        </button>
        {key &&
          result.allow_export &&
          result.export_panels?.includes(instances.get(key)?.id ?? key) && (
            <Menu {...reportMenu} withinPortal={!fullscreen}>
              <Menu.Target>
                <button aria-label={'Меню панели' + suffix} title="Меню панели">
                  <Ellipsis size={15} aria-hidden />
                </button>
              </Menu.Target>
              <Menu.Dropdown
                onClick={({ currentTarget }) => {
                  const trigger = currentTarget.getAttribute('aria-labelledby');
                  if (trigger) document.getElementById(trigger)?.focus({ preventScroll: true });
                }}
              >
                <Menu.Item aria-haspopup="dialog" onClick={() => downloadPanel.current?.(key)}>
                  Скачать данные
                </Menu.Item>
              </Menu.Dropdown>
            </Menu>
          )}
      </div>
    );
  }
  function toggleGroup(id: string, open: boolean) {
    setGroups((prev) => (prev.get(id) === open ? prev : new Map(prev).set(id, open)));
  }
  const navigate = useNavigate();
  const [detail, setDetail] = useState<{ title: string; fields?: Values; message?: string }>();
  function activate(
    key: string,
    action: DashboardAction,
    row: Record<string, string | number | null>,
  ) {
    const { target, kind } = action;
    if (!id && ['dashboard', 'report', 'explore'].includes(kind)) return;
    const title = heading(key);
    const failed = () =>
      setDetail({ title, message: 'Действие недоступно. Проверьте поля и параметры перехода.' });
    switch (kind) {
      case 'details':
        return setDetail({ title, fields: row });
      case 'explore': {
        const instance = instances.get(key);
        const source = exploration(
          id,
          result.version,
          instance?.id ?? key,
          values,
          instance?.repeat,
        );
        if (state.status !== 'authenticated' || !can(state.me, 'reports')) return failed();
        const panelKey = crypto.randomUUID();
        client.setQueryData(panelActionKey(version, state.me.id, panelKey), {
          kind: 'dashboard',
          ...source,
        });
        return void navigate(linkTo('/exploration'), { state: { panelKey } });
      }
      case 'tab':
        if (!target || !tabs.some((tab) => tab.id === target)) return failed();
        return setTab(target);
      case 'url': {
        const url = externalLink(action.url ?? '');
        if (!url) return failed();
        window.open(url, '_blank', 'noopener,noreferrer');
        return;
      }
    }
    const params = mappedValues(action.params ?? {}, row);
    if (!params) return failed();
    if (kind === 'filter') {
      const next = filterValues(filters, params);
      const [name] = Object.keys(params);
      if (!next || !name) return failed();
      if (
        options.choices.some((field) => field.id === name) &&
        (!list || !Object.hasOwn(list, name) || !list[name]?.includes(params[name]!))
      )
        return failed();
      return apply(changeFilter(filters, values, name, next[name]));
    }
    if (!target) return failed();
    if (kind === 'dashboard')
      return void navigate(linkTo('/dashboards/:id', { id: target }), {
        state: { dashboardParams: params },
      });
    if (kind === 'report') {
      const actionKey = crypto.randomUUID();
      client.setQueryData(reportActionKey(version, target, actionKey), {
        filter: false,
        values: params,
      });
      void navigate(linkTo('/reports/:id', { id: target }), { state: { actionKey } });
    }
  }
  const menuId = useId();
  const menuButton = useRef<HTMLButtonElement>(null);
  const tvButton = useRef<HTMLButtonElement>(null);
  function exitTv() {
    setTv(false);
    requestAnimationFrame(() => (menuButton.current ?? tvButton.current)?.focus());
  }
  useHotkeys(tv ? [['Escape', exitTv]] : []);
  const FullscreenIcon = fullscreen ? Minimize : Maximize;
  function panel(key: string) {
    const current = panels.get(key);
    const result = current?.result;
    return (
      <article
        className={css.panel}
        ref={observe}
        data-panel={key}
        key={key}
        aria-busy={!!current?.loading}
      >
        <div className={css.heading}>
          <h3 tabIndex={-1} ref={key === targetKey ? focusTarget : undefined}>
            {heading(key)}
          </h3>
          {excludedFilters(filters, values, instances.get(key)?.id ?? key).map((id) => (
            <span key={id}>Без фильтра «{id}»</span>
          ))}
          {current?.received && (
            <time
              dateTime={current.received.toISOString()}
              title={current.received.toLocaleString('ru-RU')}
            >
              {current.received.toLocaleTimeString('ru-RU')}
            </time>
          )}
          {controls(key)}
        </div>
        {current?.error && <p role="alert">{current.error}</p>}
        {result?.warning && <p role="status">{result.warning}</p>}
        {result?.static ? (
          <StaticPanel view={result.static} />
        ) : result?.visualization ? (
          <Visualization
            view={result.visualization}
            data={result.data}
            actions={result.actions}
            onAction={(action, row) => activate(key, action, row)}
          />
        ) : result ? (
          <p role="status">Нет данных</p>
        ) : (
          !current?.error && <p role="status">Загружаем панель…</p>
        )}
      </article>
    );
  }
  const phone = useMediaQuery('(width < 768px)', undefined, { getInitialValueInEffect: false });
  const compact = useMediaQuery('(width < 1051px)', undefined, { getInitialValueInEffect: false });
  const device: Device = phone ? 'phone' : compact ? 'tablet' : 'desktop';
  const grid = {
    panel,
    targetKey,
    groups,
    toggleGroup,
    layout,
    responsive,
    labels,
    device,
  };
  return (
    <section ref={ref} className={css.viewer} data-tv={tv || undefined}>
      {detail && (
        <dialog
          className={css.detail}
          aria-label={detail.title}
          ref={(element) => {
            element?.showModal();
          }}
          onClose={() => setDetail(undefined)}
        >
          <h3>{detail.title}</h3>
          {detail.message && <p role="status">{detail.message}</p>}
          {detail.fields && (
            <dl>
              {Object.entries(detail.fields).map(([field, value]) => (
                <div key={field}>
                  <dt>{field}</dt>
                  <dd>{String(value ?? '—')}</dd>
                </div>
              ))}
            </dl>
          )}
          <form method="dialog">
            <button>Закрыть</button>
          </form>
        </dialog>
      )}
      <ActionBar>
        {!tv && back}
        <h2>{name}</h2>
        {(phone || !filters.length) && controls()}
        {phone && !tv && (
          <button ref={menuButton} aria-label="Меню дашборда" popoverTarget={menuId}>
            <Ellipsis size={15} aria-hidden />
          </button>
        )}
        <div id={menuId} className={css.actions} popover={phone && !tv ? 'auto' : undefined}>
          {phone && !tv && <div className={css.controls}>{autoRefresh()}</div>}
          {!tv && result.allow_export && (
            <DownloadData
              ref={downloadPanel}
              restoreFocus={() => menuButton.current?.focus()}
              rowCount={(key) => panels.get(key)?.result?.data?.rows.length}
              id={id}
              result={result}
              values={values}
              changes={form.changes}
              items={items}
              tabs={tabs}
              device={device}
              instances={instances}
            />
          )}
          {!tv && (
            <button
              onClick={() => {
                setUnavailable(!document.fullscreenEnabled);
                void toggle().catch(() => setUnavailable(true));
              }}
            >
              <FullscreenIcon size={15} aria-hidden />
              {fullscreen ? 'Выйти из полноэкранного режима' : 'На весь экран'}
            </button>
          )}
          <button ref={tvButton} onClick={() => (tv ? exitTv() : setTv(true))}>
            <Tv size={15} aria-hidden />
            {tv ? 'Выйти из режима телевизора' : 'Режим телевизора'}
          </button>
        </div>
      </ActionBar>
      {unavailable && !tv && <p role="alert">Полноэкранный режим недоступен в этом браузере.</p>}
      {!!filters.length && (
        <div className={css.heading}>
          <Filters
            phone={!!phone}
            key={id ? search : JSON.stringify(values)}
            id={id}
            form={form}
            panelName={(id) => '«' + heading(id) + '»'}
            entry={entry}
            applied={values}
            apply={apply}
          />
          {!phone && controls()}
        </div>
      )}
      {[...(messages.get('') ?? []), ...(tab ? (messages.get(tab) ?? []) : [])].map(
        (message, i) => (
          <p role="status" key={i}>
            {message}
          </p>
        ),
      )}
      {(!!items.length || (!tabs.length && !messages.has(''))) && <Grid items={items} {...grid} />}
      {tabs[0] && (
        <Tabs unstyled value={tab} onChange={setTab} keepMounted={false}>
          <Tabs.List className={css.tabs} aria-label="Вкладки дашборда">
            {tabs.map((tab) => (
              <Tabs.Tab key={tab.id} value={tab.id}>
                {tab.id}
              </Tabs.Tab>
            ))}
          </Tabs.List>
          {tabs.map((tab) => (
            <Tabs.Panel key={tab.id} value={tab.id}>
              <Grid items={tab.items ?? []} {...grid} />
            </Tabs.Panel>
          ))}
        </Tabs>
      )}
    </section>
  );
}

function Grid({
  items,
  targetKey,
  layout,
  device,
  responsive,
  panel,
  groups,
  toggleGroup,
  labels,
}: {
  labels: Map<string, string>;
  items: DashboardItems;
  targetKey: string;
  layout: ViewDashboardResponse['layout'];
  device: Device;
  responsive: ViewDashboardResponse['responsive'];
  panel: (key: string) => React.ReactNode;
  groups: Selection['groups'];
  toggleGroup: (id: string, open: boolean) => void;
}) {
  function groupBlock(
    group: NonNullable<DashboardItems[number]['group']>,
    children: React.ReactNode,
  ) {
    return (
      <details
        className={css.group}
        key={'group:' + group.id}
        open={groups.get(group.id) ?? (!group.collapsed || group.panels.includes(targetKey))}
        onToggle={(event) => toggleGroup(group.id, event.currentTarget.open)}
      >
        <summary>{labels.get(group.id) ?? group.id}</summary>
        {children}
      </details>
    );
  }
  const rows = gridRows(items, layout, device, responsive).filter((row) => row.ids.length);
  if (!rows.length) return <p role="status">Нет панелей.</p>;
  if (rows.some((row) => row.hasLayout))
    return <GridRows rows={rows} panel={panel} group={groupBlock} />;
  return (
    <div className={css.grid}>
      {rows.map(({ group, ids }) =>
        group
          ? groupBlock(group, <div className={css.grid}>{ids.map(panel)}</div>)
          : ids.map(panel),
      )}
    </div>
  );
}
