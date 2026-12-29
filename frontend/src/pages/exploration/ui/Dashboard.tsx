import { useLayoutEffect, useState } from 'react';
import { useSession } from '../../../entities/session';
import {
  changeFilter,
  expand,
  FilterFields,
  hasRepeat,
  panelTitle,
  useOptions,
  validFilters,
  type Values,
} from '../../../features/dashboard-filters';
import {
  listDashboards,
  pageParams,
  readError,
  viewDashboard,
  type ViewDashboardResponse,
  type DashboardSummary,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Failure } from '../../../shared/ui/Failure';
import { Paging } from '../../../shared/ui/Paging';
import { panelSettings, type PanelRequest } from '../model/library';
import { denied, execute, type Props } from './PrismTable';
import css from './Exploration.module.css';

export function Dashboard(props: Props & { initial?: PanelRequest }) {
  const { settings, change, unavailable } = props;
  const me = useSession();
  const [page, setPage] = useState(1);
  const { limit } = pageParams();
  const id = typeof settings.dashboard_id === 'string' ? settings.dashboard_id : '';
  const base = ['exploration', me.id, 'catalog', 'dashboards'];
  const list = useSourceQuery([...base, page], true, async (signal) => {
    const response = await listDashboards({
      query: { published: true, limit, offset: (page - 1) * limit },
      signal,
    });
    if (!response.data) throw readError(response);
    return response.data;
  });
  const board = useSourceQuery([...base, id], !!id, async (signal) => {
    const response = await viewDashboard({ path: { id }, body: { panels: [] }, signal });
    if (!response.data) throw readError(response);
    return response.data;
  });
  const changed = !!board.data && !!settings.version && board.data.version !== settings.version;
  const inaccessible = denied(board.error) || denied(list.error) || changed;
  useLayoutEffect(() => {
    if (id && inaccessible) unavailable('dashboard', id);
  }, [id, inaccessible, unavailable]);
  if (list.error) return <Failure error={list.error} retry={() => list.refetch()} />;
  if (!list.data || list.isFetching) return <p role="status">Загружаем дашборды…</p>;
  const items: DashboardSummary[] = list.data.items;
  if (!items.length && !id && !list.data.total)
    return <p role="status">Нет доступных дашбордов.</p>;
  return (
    <>
      {list.data.total > limit && <Paging page={page} total={list.data.total} setPage={setPage} />}
      <div className={css.fields}>
        <label>
          Дашборд
          <select value={id} onChange={(e) => change({ dashboard_id: e.target.value })}>
            <option value="">Выберите дашборд</option>
            {id && !items.some((item) => item.id === id) && (
              <option value={id}>{board.data?.name ?? 'Выбранный дашборд'}</option>
            )}
            {items.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </select>
        </label>
      </div>
      {board.isFetching ? (
        <p role="status">Загружаем панели…</p>
      ) : board.error ? (
        <Failure error={board.error} retry={() => board.refetch()} />
      ) : changed ? (
        <p role="alert">
          Публикация изменилась.{' '}
          <button onClick={() => change({ dashboard_id: id })}>Выбрать панель заново</button>
        </p>
      ) : (
        board.data &&
        (board.data.data_panels?.length ? (
          <Panel
            key={id}
            {...props}
            id={id}
            board={board.data}
            reload={() => void board.refetch()}
          />
        ) : (
          <p role="status">Нет панелей с данными.</p>
        ))
      )}
    </>
  );
}

function Panel({
  id,
  board,
  reload,
  settings,
  initial,
  change,
  submit,
  unavailable,
  busy,
}: Props & {
  id: string;
  board: ViewDashboardResponse;
  reload: () => void;
  initial?: PanelRequest;
}) {
  const { version, filters: fields = [] } = board;
  const [filters, setFilters] = useState<Values>(
    initial?.filters ??
      (settings.filters && typeof settings.filters === 'object' && !Array.isArray(settings.filters)
        ? (settings.filters as Values)
        : {}),
  );
  const [repeat, setRepeat] = useState(
    initial?.repeat ?? (settings.repeat as PanelRequest['repeat']),
  );
  const options = useOptions(
    id,
    version,
    fields,
    filters,
    (error) => {
      if (!error) reload();
      else if (denied(error)) unavailable('dashboard', id);
    },
    hasRepeat(board),
  );
  const loading = options.isFetching || options.input !== options.delayed;
  const data =
    options.error || options.isPlaceholderData || options.data?.version !== version
      ? undefined
      : options.data;
  const expanded = expand(board, data?.options, filters);
  const panels = [...expanded.items, ...expanded.tabs.flatMap((tab) => tab.items ?? [])]
    .flatMap((item) => item.group?.panels ?? (item.panel ? [item.panel] : []))
    .map((key) => {
      const instance = expanded.instances.get(key);
      return {
        key,
        id: instance?.id ?? key,
        label: instance?.label ?? panelTitle(board, key),
        repeat: instance?.repeat,
      };
    })
    .filter((panel) => board.data_panels?.includes(panel.id));
  const current = panels.find(
    (p) =>
      p.id === settings.panel_id &&
      p.repeat?.id === repeat?.id &&
      p.repeat?.value === repeat?.value,
  );
  const valid = validFilters(fields, filters);
  const disabled = busy || loading || !current || !valid || !!options.error;
  function select(next: Values, panel: { id: string; repeat?: PanelRequest['repeat'] }) {
    setFilters(next);
    setRepeat(panel.repeat);
    change(
      panelSettings({
        dashboard_id: id,
        version,
        panel_id: panel.id,
        filters: next,
        repeat: panel.repeat,
      }),
    );
  }
  return (
    <>
      <form
        className={css.fields}
        onSubmit={(event) => {
          event.preventDefault();
          if (current && !disabled)
            submit({
              kind: 'dashboard',
              dashboard_id: id,
              version,
              panel_id: current.id,
              filters,
              repeat: current.repeat,
            });
        }}
      >
        {!!fields.length && (
          <FilterFields
            fields={fields}
            values={filters}
            options={data?.options ?? {}}
            warnings={data?.option_warnings ?? {}}
            loading={loading}
            onChange={(name, value) =>
              select(changeFilter(fields, filters, name, value), {
                id: typeof settings.panel_id === 'string' ? settings.panel_id : '',
                repeat,
              })
            }
          />
        )}
        <label>
          Панель · версия {version}
          <select
            value={current?.key ?? ''}
            onChange={(event) =>
              select(filters, panels.find((p) => p.key === event.target.value) ?? { id: '' })
            }
          >
            <option value="">Выберите панель</option>
            {panels.map((panel) => (
              <option key={panel.key} value={panel.key}>
                {panel.label}
              </option>
            ))}
          </select>
        </label>
        {execute(disabled)}
      </form>
      {!valid && <p role="alert">Проверьте значения и границы фильтров.</p>}
      {options.error ? (
        <Failure error={options.error} retry={() => options.refetch()} />
      ) : (
        Array.from(expanded.messages.values())
          .flat()
          .map((message) => (
            <p key={message} role="status">
              {message}
            </p>
          ))
      )}
    </>
  );
}
