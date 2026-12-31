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
import { Menu, Tabs, VisuallyHidden } from '@mantine/core';
import { useFullscreen, useHotkeys, useMediaQuery, useViewportSize } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  Check,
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
  isTemporaryReadError,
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
import { commonReceived, keysOf, gridRows, type Device, type Group } from '../model/grid';
import { excludedFilters, panelNames, panelSummary } from '../model/filters';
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
          session.failure?.code === 'csrf_failed' && (
            <button onClick={() => clearFailure(path)}>Повторить загрузку</button>
          )
        ) : error ? (
          <Failure
            error={error}
            retry={isTemporaryReadError(error) ? () => refetch() : undefined}
          />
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

const minutes = [1, 5, 15, 30, 60];

function receivedTime(date: Date, detailed: boolean) {
  return (
    <time dateTime={date.toISOString()} title={date.toLocaleString('ru-RU')}>
      {detailed ? 'Получено ' + date.toLocaleString('ru-RU') : date.toLocaleTimeString('ru-RU')}
    </time>
  );
}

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
  const presenting = tv || fullscreen;
  const [preview, setPreview] = useState(0);
  const viewport = useViewportSize();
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
  function setIntervalFor(key: string, value: number) {
    const next = new Map(intervals);
    if (value === -1) next.delete(key);
    else next.set(key, value);
    setIntervals(next);
  }
  function autoRefresh() {
    return (
      <label>
        Автообновление{' '}
        <select
          aria-label="Автообновление"
          value={intervals.get('') ?? 0}
          onChange={(event) => setIntervalFor('', Number(event.target.value))}
        >
          <option value="0">Выкл.</option>
          {minutes.map((n) => (
            <option key={n} value={n}>
              {n} мин
            </option>
          ))}
        </select>
      </label>
    );
  }
  function controls() {
    if (presenting) return null;
    return (
      <div className={css.controls}>
        {!phone && autoRefresh()}
        <button
          className={!form.dirty ? css.save : undefined}
          aria-label="Обновить текущие данные"
          title="Обновить текущие данные"
          onClick={() => {
            if (repeated) void options.refetch();
            refresh();
          }}
        >
          <RefreshCw size={15} aria-hidden />
          {!phone && 'Обновить текущие данные'}
        </button>
      </div>
    );
  }
  function panelMenu(key: string) {
    const panelId = instances.get(key)?.id ?? key;
    const current = panels.get(key);
    return (
      <Menu {...reportMenu} withinPortal={!fullscreen}>
        <Menu.Target>
          <button
            className={css.panelMenu}
            aria-label={'Меню панели ' + heading(key)}
            title="Меню панели"
          >
            <Ellipsis size={15} aria-hidden />
          </button>
        </Menu.Target>
        <Menu.Dropdown
          onClick={({ currentTarget }) => {
            const trigger = currentTarget.getAttribute('aria-labelledby');
            if (trigger) document.getElementById(trigger)?.focus({ preventScroll: true });
          }}
        >
          <Menu.Item disabled={!!current?.loading} onClick={() => refresh(key)}>
            Обновить
          </Menu.Item>
          {result.allow_export && result.export_panels?.includes(panelId) && (
            <Menu.Item aria-haspopup="dialog" onClick={() => downloadPanel.current?.(key)}>
              Скачать данные
            </Menu.Item>
          )}
          {canCreateAlert && current?.result?.data && (
            <Menu.Item
              onClick={() => {
                const params = new URLSearchParams({ dashboard: id, panel: panelId });
                void navigate(linkTo('/alert-rules/new') + '?' + params);
              }}
            >
              Создать оповещение
            </Menu.Item>
          )}
          <Menu.Label>Автообновление</Menu.Label>
          {[-1, 0, ...minutes].map((n) => {
            const selected = (intervals.get(key) ?? -1) === n;
            return (
              <Menu.Item
                key={n}
                rightSection={selected && <Check size={15} aria-hidden />}
                onClick={() => setIntervalFor(key, n)}
              >
                {n === -1 ? 'Общий' : n === 0 ? 'Выкл.' : n + ' мин'}
                {selected && <VisuallyHidden> выбрано</VisuallyHidden>}
              </Menu.Item>
            );
          })}
        </Menu.Dropdown>
      </Menu>
    );
  }
  function toggleGroup(id: string, open: boolean) {
    setGroups((prev) => (prev.get(id) === open ? prev : new Map(prev).set(id, open)));
  }
  const navigate = useNavigate();
  const [detail, setDetail] = useState<{
    key: string;
    width: number;
    height: number;
    title: string;
    fields?: Values;
    message?: string;
  }>();
  function activate(
    key: string,
    action: DashboardAction,
    row: Record<string, string | number | null>,
  ) {
    const { target, kind } = action;
    if (!id && ['dashboard', 'report', 'explore'].includes(kind)) return;
    const origin = {
      key,
      title: heading(key),
      width: window.innerWidth,
      height: window.innerHeight,
    };
    const failed = () =>
      setDetail({
        ...origin,
        message: 'Действие недоступно. Проверьте поля и параметры перехода.',
      });
    switch (kind) {
      case 'details':
        return setDetail({ ...origin, fields: row });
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
  const fullButton = useRef<HTMLButtonElement>(null);
  const exitButton = useRef<HTMLButtonElement>(null);
  const previousMode = useRef<'full' | 'tv' | null>(null);
  const returnY = useRef(0);
  useLayoutEffect(() => {
    if (presenting) exitButton.current?.focus();
    else if (previousMode.current) {
      const trigger = previousMode.current === 'tv' ? tvButton : fullButton;
      window.scrollTo(0, returnY.current);
      (menuButton.current ?? trigger.current)?.focus();
    }
    previousMode.current = tv ? 'tv' : fullscreen ? 'full' : null;
  }, [presenting, fullscreen, tv]);
  function exitPresentation() {
    if (fullscreen) void toggle().catch(() => setUnavailable(true));
    else {
      setPreview(0);
      setTv(false);
    }
  }
  useHotkeys(presenting && !detail ? [['Escape', exitPresentation]] : [], ['INPUT', 'TEXTAREA']);
  function panel(key: string) {
    const current = panels.get(key);
    const content = current?.result;
    const instance = instances.get(key);
    const panelId = instance?.id ?? key;
    const kind = content?.visualization?.kind;
    const slice =
      (presenting || kind === 'table' || kind === 'conditional_table' || kind === 'pivot') &&
      panelSummary(result, panelId, values, instance?.repeat, presenting);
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
          {slice && <span>{slice}</span>}
          {excludedFilters(filters, values, panelId).map((id) => (
            <span key={id}>Без фильтра «{id}»</span>
          ))}
          {intervals.has(key) && (
            <span>
              Автообновление: {intervals.get(key) ? intervals.get(key) + ' мин' : 'Выкл.'}
            </span>
          )}
          {current?.loading && current.result && <span role="status">Обновляем…</span>}
          {!common && current?.received && receivedTime(current.received, presenting)}
          {!presenting && panelMenu(key)}
        </div>
        {current?.error && <p role="alert">{current.error}</p>}
        {content?.warning && <p role="status">{content.warning}</p>}
        {content?.static ? (
          <StaticPanel view={content.static} />
        ) : content?.visualization ? (
          <Visualization
            view={content.visualization}
            data={content.data}
            actions={content.actions}
            onAction={(action, row) => activate(key, action, row)}
          />
        ) : content ? (
          <p role="status">Нет данных</p>
        ) : (
          !current?.error && <p role="status">Загружаем панель…</p>
        )}
      </article>
    );
  }
  const phone = useMediaQuery('(width < 768px)', undefined, { getInitialValueInEffect: false });
  const compact = useMediaQuery('(width < 1051px)', undefined, { getInitialValueInEffect: false });
  const device: Device = preview ? 'desktop' : phone ? 'phone' : compact ? 'tablet' : 'desktop';
  function groupOpen(group: Group) {
    return groups.get(group.id) ?? (!group.collapsed || group.panels.includes(targetKey));
  }
  const activeItems = [...items, ...(tabs.find((t) => t.id === tab)?.items ?? [])];
  const activeKeys = keysOf(activeItems.filter(({ group }) => !group || groupOpen(group))).filter(
    (id) => !responsive?.[id]?.[device]?.hidden,
  );
  const common = commonReceived(activeKeys, panels);
  const grid = {
    panel,
    groupOpen,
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
          onClose={({ currentTarget }) => {
            const panel = currentTarget.parentElement?.querySelector(
              `[data-panel="${CSS.escape(detail.key)}"]`,
            );
            const source = panel?.querySelector(':focus') ?? panel?.querySelector('[role="img"]');
            const rect = source?.getBoundingClientRect();
            if (
              rect &&
              (detail.width !== window.innerWidth ||
                detail.height !== window.innerHeight ||
                rect.bottom <= 0 ||
                rect.top >= window.innerHeight)
            )
              source?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
            setDetail(undefined);
          }}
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
        {!presenting && back}
        <h2>{name}</h2>
        {common && receivedTime(common, presenting)}
        {(phone || !filters.length) && controls()}
        {presenting ? (
          <>
            {tv && (
              <label className={css.controls}>
                Предпросмотр телевизора
                <select
                  value={preview}
                  onChange={(event) => setPreview(Number(event.target.value))}
                >
                  <option value={0}>Текущее окно</option>
                  <option value={1280}>1280 × 720</option>
                  <option value={1920}>1920 × 1080</option>
                </select>
              </label>
            )}
            <button
              ref={exitButton}
              aria-label={tv ? 'Выйти из режима телевизора' : 'Выйти из полноэкранного режима'}
              onClick={exitPresentation}
            >
              <Minimize size={15} aria-hidden />
              Выйти
            </button>
          </>
        ) : (
          <>
            {phone && (
              <button ref={menuButton} aria-label="Меню дашборда" popoverTarget={menuId}>
                <Ellipsis size={15} aria-hidden />
              </button>
            )}
            <div id={menuId} className={css.actions} popover={phone ? 'auto' : undefined}>
              {phone && <div className={css.controls}>{autoRefresh()}</div>}
              {result.allow_export && (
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
              <button
                ref={fullButton}
                onClick={() => {
                  returnY.current = window.scrollY;
                  setUnavailable(!document.fullscreenEnabled);
                  void toggle().catch(() => setUnavailable(true));
                }}
              >
                <Maximize size={15} aria-hidden />
                На весь экран
              </button>
              <button
                ref={tvButton}
                onClick={() => {
                  returnY.current = window.scrollY;
                  setTv(true);
                }}
              >
                <Tv size={15} aria-hidden />
                Режим телевизора
              </button>
            </div>
          </>
        )}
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
      <div
        className={css.panels}
        style={
          preview
            ? ({
                width: preview - 20,
                marginInline: 'auto',
                zoom: Math.min(
                  1,
                  (viewport.width - 20) / preview,
                  (viewport.height - 20) / ((preview * 9) / 16),
                ),
                '--screen-height': (preview * 9) / 16 + 'px',
              } as React.CSSProperties)
            : undefined
        }
      >
        {[...(messages.get('') ?? []), ...(tab ? (messages.get(tab) ?? []) : [])].map(
          (message, i) => (
            <p role="status" key={i}>
              {message}
            </p>
          ),
        )}
        {(!!items.length || (!tabs.length && !messages.has(''))) && (
          <Grid items={items} {...grid} />
        )}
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
      </div>
    </section>
  );
}

function Grid({
  items,
  groupOpen,
  layout,
  device,
  responsive,
  panel,
  toggleGroup,
  labels,
}: {
  labels: Map<string, string>;
  items: DashboardItems;
  groupOpen: (group: Group) => boolean;
  layout: ViewDashboardResponse['layout'];
  device: Device;
  responsive: ViewDashboardResponse['responsive'];
  panel: (key: string) => React.ReactNode;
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
        open={groupOpen(group)}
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
