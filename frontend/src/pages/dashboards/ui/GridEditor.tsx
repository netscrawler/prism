import { useQueryClient } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import { GripVertical, Plus } from 'lucide-react';
import { useLayoutEffect, useState, type PointerEvent } from 'react';
import type { DashboardItems, DashboardLayout, DashboardResult } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { StaticPanel } from '../../../shared/ui/StaticPanel';
import { Visualization } from '../../../shared/ui/Visualization';
import {
  allowsPlacement,
  gridRows,
  patchDevice,
  placePanel,
  position,
  type Definition,
  type Device,
  type Group,
  type Panel,
} from '../model/grid';
import { Library, type LibraryState } from './Library';
import { PanelActions } from './PanelActions';
import { StaticSettings } from './StaticSettings';
import { Settings } from './Settings';
import { GridRows } from './GridRows';
import css from './Grid.module.css';

type Props = {
  dashboard: string;
  etag: string;
  definition: Definition;
  change: (next: Definition, graph?: { panel: string; text: string }) => void;
  saved: boolean;
  raw: string;
  reload: () => void;
  preview?: DashboardResult;
};

const kinds = { panel: 'панель', group: 'группу', tab: 'вкладку' };
const devices = { desktop: 'Компьютер', tablet: 'Планшет', phone: 'Телефон' };

type Dialog = { insert?: string; target?: string; restore?: LibraryState; active?: string };

export function GridEditor({
  dashboard,
  etag,
  definition,
  change,
  preview,
  raw,
  saved,
  reload,
}: Props) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const entry = ['dashboard-library-input', version, dashboard, etag];
  const [library, open] = useState(() => client.getQueryData<Dialog>(entry));
  useLayoutEffect(() => {
    client.removeQueries({ queryKey: ['dashboard-library-input', version, dashboard] });
  }, [client, version, dashboard]);
  const { panels, tabs = [], variables = [] } = definition;
  const [device, setDevice] = useState<Device>('desktop');
  const [active, setActive] = useState(library?.active ?? '');
  const [picked, pick] = useState('');
  const [newId, setId] = useState('');
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState(false);
  const pages = [{ id: '', items: definition.items }, ...tabs];
  const page = pages.find((t) => t.id === active) ?? pages[0]!;
  const items = page.items ?? [];
  const locations = pages.flatMap((t) => {
    const title = t.id ? 'Вкладка ' + t.id : 'Дашборд';
    return [
      { value: t.id, title },
      ...(t.items ?? []).flatMap(({ group }) =>
        group ? [{ value: t.id + '/' + group.id, title: title + ' · ' + group.id }] : [],
      ),
    ];
  });
  const layout = Object.fromEntries(panels.flatMap((p) => (p.layout ? [[p.id, p.layout]] : [])));
  const responsive = Object.fromEntries(
    panels.flatMap((p) => (p.responsive ? [[p.id, p.responsive]] : [])),
  );
  const rows = gridRows(items, layout, device, responsive);
  const hidden = rows.flatMap((row) => row.hidden);
  const selected = rows.find((row) => row.cells.has(picked)) ?? rows.find((row) => row.ids.length);
  const id = selected?.cells.has(picked) ? picked : selected?.ids[0];
  const panel = panels.find((p) => p.id === id);
  const cell = id && selected?.cells.get(id);
  const location = page.id + (selected?.group ? '/' + selected.group.id : '');
  function setItems(next: DashboardItems) {
    change(
      page.id
        ? { ...definition, tabs: tabs.map((t) => (t.id === page.id ? { ...t, items: next } : t)) }
        : { ...definition, items: next },
    );
  }
  function updateGroup(group: Group, patch: Partial<Group>) {
    setItems(
      items.map((item) => (item.group === group ? { group: { ...group, ...patch } } : item)),
    );
  }
  function updatePanel(target: Panel, patch: Partial<Panel>) {
    change({ ...definition, panels: panels.map((p) => (p === target ? { ...p, ...patch } : p)) });
  }
  function repeatField(target: Panel | Group) {
    const isGroup = 'panels' in target;
    const ids = isGroup ? target.panels : [target.id];
    const group = isGroup ? target : selected?.group;
    const nested = isGroup ? panels.some((p) => p.repeat && ids.includes(p.id)) : group?.repeat;
    const options = variables.filter(
      (v) =>
        !nested &&
        v.id &&
        (v.type === 'single' || v.type === 'multi') &&
        ids.some(
          (key) =>
            !v.exclude?.includes(key) &&
            (v.scope === 'dashboard' ||
              (v.scope === 'tab' && v.target === page.id) ||
              (v.scope === 'group' && v.target === group?.id) ||
              (v.scope === 'panel' && v.target === key)),
        ),
    );
    if (!target.repeat && !options.length) return null;
    const label = isGroup ? 'Повторять группу' : 'Повторять панель';
    return (
      <label>
        {label}
        <select
          aria-label={label + ' ' + target.id}
          value={target.repeat ?? ''}
          onChange={(e) => {
            const repeat = e.target.value || undefined;
            if (isGroup) updateGroup(target, { repeat });
            else updatePanel(target, { repeat });
          }}
        >
          <option value="">Без повторения</option>
          {target.repeat && !options.some((v) => v.id === target.repeat) && (
            <option disabled value={target.repeat}>
              {target.repeat} (недоступно)
            </option>
          )}
          {options.map((v) => (
            <option key={v.id}>{v.id}</option>
          ))}
        </select>
      </label>
    );
  }
  function add(kind: keyof typeof kinds, library = false) {
    const used = new Set([
      ...panels.map((p) => p.id),
      ...locations.map((loc) => loc.value.split('/').pop()),
    ]);
    let index = 1;
    while (used.has(kind + '_' + index)) index++;
    const key = newId || kind + '_' + index;
    if (!/^[a-z0-9_]{1,64}$/.test(key)) return setError('Используйте до 64 символов a–z, 0–9 и _.');
    if (used.has(key)) return setError('ID уже занят.');
    setError('');
    if (library) return open({ insert: key });
    setId('');
    if (kind === 'tab') {
      change({ ...definition, tabs: [...tabs, { id: key, items: [] }] });
      setActive(key);
    } else if (kind === 'group') {
      setItems([...items, { group: { id: key, panels: [] } }]);
    } else {
      change(placePanel({ ...definition, panels: [...panels, { id: key }] }, key, page.id));
      pick(key);
    }
  }
  function resize(key: string, next: DashboardLayout) {
    const row = rows.find((row) => row.cells.has(key))!;
    change(position(definition, row, key, next, device));
  }
  function configure(key: string, patch: { order?: number; hidden?: boolean }) {
    pick(key);
    change({
      ...definition,
      panels: panels.map((p) => (p.id === key ? patchDevice(p, device, patch) : p)),
    });
  }
  function move(destination: string) {
    if (!id) return;
    change(placePanel(definition, id, destination));
    setActive(destination.split('/')[0]!);
    pick(id);
  }
  function drag(event: PointerEvent<HTMLButtonElement>, key: string, start: DashboardLayout) {
    if (event.button !== 0 || !event.isPrimary || matchMedia('(max-width:767px)').matches) return;
    const handle = event.currentTarget;
    const card = handle.closest('article')!;
    const grid = card.parentElement!.parentElement!;
    const style = getComputedStyle(grid);
    const gap = parseFloat(style.gap);
    const width = (grid.clientWidth + gap) / 12;
    const height = parseFloat(style.gridAutoRows) + gap;
    const { clientX, clientY, pointerId } = event;
    pick(key);
    handle.setPointerCapture(pointerId);
    let x = start.x,
      y = start.y;
    handle.onpointermove = (e) => {
      x = Math.max(0, Math.min(12 - start.w, start.x + Math.round((e.clientX - clientX) / width)));
      y = Math.max(0, Math.min(999, start.y + Math.round((e.clientY - clientY) / height)));
      card.style.translate = (x - start.x) * width + 'px ' + (y - start.y) * height + 'px';
    };
    handle.onlostpointercapture = () => {
      card.style.translate = '';
      handle.onpointermove = handle.onpointerup = handle.onlostpointercapture = null;
    };
    handle.onpointerup = () => {
      if (x !== start.x || y !== start.y) resize(key, { ...start, x, y });
    };
  }

  return (
    <div className={css.editor}>
      <aside className={css.tools}>
        <h3>Добавить</h3>
        <input
          aria-label="ID нового элемента"
          placeholder="ID по желанию"
          maxLength={64}
          value={newId}
          onChange={(e) => {
            setError('');
            setId(e.target.value);
          }}
        />
        {error && <p role="alert">{error}</p>}
        {(Object.keys(kinds) as (keyof typeof kinds)[]).map((kind) => (
          <button key={kind} aria-label={'Добавить ' + kinds[kind]} onClick={() => add(kind)}>
            <Plus size={14} aria-hidden />
            {kind === 'panel' ? 'Панель' : kind === 'group' ? 'Группа' : 'Вкладка'}
          </button>
        ))}
        <button disabled={!saved} onClick={() => add('panel', true)}>
          Из библиотеки
        </button>
      </aside>
      {library && (
        <Library
          target={panels.find((p) => p.id === library.target)}
          restore={library.restore}
          remember={(restore) =>
            client.setQueryData(entry, { ...library, active: page.id, restore })
          }
          raw={raw}
          shared={definition.nodes}
          close={() => open(undefined)}
          reload={reload}
          insert={
            library.insert
              ? (content, nodes) => {
                  const key = library.insert!;
                  const next = placePanel(
                    { ...definition, panels: [...panels, { ...content, id: key }] },
                    key,
                    page.id,
                  );
                  change(next, nodes ? { panel: key, text: nodes } : undefined);
                  pick(key);
                  setId('');
                  open(undefined);
                }
              : undefined
          }
        />
      )}
      <section>
        <div className={css.pages} role="group" aria-label="Макет устройства">
          {(Object.keys(devices) as Device[]).map((key) => (
            <button key={key} aria-pressed={device === key} onClick={() => setDevice(key)}>
              {devices[key]}
            </button>
          ))}
        </div>
        <div className={css.pages}>
          {pages.map((t) => (
            <button key={t.id} aria-pressed={t.id === page.id} onClick={() => setActive(t.id)}>
              {t.id || 'Дашборд'}
            </button>
          ))}
          {page.id &&
            !items.length &&
            !variables.some((v) => v.scope === 'tab' && v.target === page.id) &&
            !panels.some((p) =>
              p.actions?.some((a) => a.kind === 'tab' && a.target === page.id),
            ) && (
              <button
                onClick={() => {
                  change({ ...definition, tabs: tabs.filter((t) => t.id !== page.id) });
                  setActive('');
                }}
              >
                Удалить пустую вкладку
              </button>
            )}
        </div>
        {!!hidden.length && (
          <div className={css.pages} role="group" aria-label="Скрытые панели">
            {hidden.map((key) => (
              <button key={key} onClick={() => configure(key, { hidden: false })}>
                Показать {key}
              </button>
            ))}
          </div>
        )}
        {!items.length && <p>Добавьте панель или группу.</p>}
        <GridRows
          rows={rows}
          group={(group, children) => (
            <section className={css.group}>
              <div className={css.pages}>
                <h3>{group.id}</h3>
                <label>
                  <input
                    type="checkbox"
                    checked={!!group.collapsed}
                    onChange={(e) => updateGroup(group, { collapsed: e.target.checked })}
                  />{' '}
                  Свернуть при открытии
                </label>
                {repeatField(group)}
                {!group.panels.length &&
                  !variables.some((v) => v.scope === 'group' && v.target === group.id) && (
                    <button onClick={() => setItems(items.filter((item) => item.group !== group))}>
                      Удалить пустую группу
                    </button>
                  )}
              </div>
              {children}
            </section>
          )}
          panel={(key, start) => {
            const result = preview?.panels[key];
            const item = panels.find((p) => p.id === key);
            return (
              <article className={css.card} data-selected={id === key || undefined}>
                <button
                  className={css.handle}
                  aria-pressed={id === key}
                  aria-label={'Переместить ' + key}
                  onClick={() => pick(key)}
                  onPointerDown={(e) => drag(e, key, start)}
                >
                  <GripVertical size={15} aria-hidden />
                  {item?.title || key}
                </button>
                {result?.warning && <p role="status">{result.warning}</p>}
                {result?.error ? (
                  <p role="alert">{result.error}</p>
                ) : result?.static ? (
                  <StaticPanel view={result.static} />
                ) : result?.visualization ? (
                  <Visualization view={result.visualization} data={result.data} />
                ) : (
                  <p>
                    {preview
                      ? 'Нет данных'
                      : item?.source || item?.static
                        ? 'Проверьте черновик для предпросмотра'
                        : 'Нет источника данных'}
                  </p>
                )}
              </article>
            );
          }}
        />
      </section>
      <aside className={css.properties}>
        {panel && cell ? (
          <>
            <h3>Панель · {panel.id}</h3>
            {panel.library ? (
              <>
                <button disabled={!saved} onClick={() => open({ target: panel.id })}>
                  Связанная панель · версия {panel.library.version}
                </button>
                <button onClick={() => updatePanel(panel, { library: undefined })}>
                  Отвязать панель
                </button>
              </>
            ) : (
              <>
                <label>
                  Заголовок панели
                  <input
                    value={panel.title ?? ''}
                    onChange={(e) => updatePanel(panel, { title: e.target.value || undefined })}
                  />
                </label>
                <button disabled={!saved} onClick={() => open({ target: panel.id })}>
                  Сохранить в библиотеку
                </button>
              </>
            )}
            <label>
              Размещение
              <select
                aria-label="Размещение"
                value={location}
                onChange={(e) => move(e.target.value)}
              >
                {locations.map((loc) => (
                  <option
                    key={loc.value}
                    value={loc.value}
                    disabled={!allowsPlacement(variables, panel.id, loc.value)}
                  >
                    {loc.title}
                  </option>
                ))}
              </select>
            </label>
            {locations.some((loc) => !allowsPlacement(variables, panel.id, loc.value)) && (
              <p>Перенос ограничен исключениями из фильтров.</p>
            )}
            {repeatField(panel)}
            <Size
              key={device + ':' + id}
              cell={cell}
              set={(layout) => resize(panel.id, layout)}
              order={panel.responsive?.[device]?.order ?? 0}
              reorder={(order) => configure(panel.id, { order })}
            />
            <button onClick={() => configure(panel.id, { hidden: true })}>Скрыть {panel.id}</button>
            {!panel.source && !panel.library && (
              <StaticSettings
                key={panel.id}
                view={panel.static}
                set={(value) => updatePanel(panel, { static: value })}
              />
            )}
            {panel.source && !panel.library && (
              <Settings
                panel={panel}
                set={(visualization) => updatePanel(panel, { visualization })}
              />
            )}
            {panel.source && (
              <PanelActions
                panel={panel}
                definition={definition}
                set={(actions) =>
                  updatePanel(panel, { actions: actions.length ? actions : undefined })
                }
              />
            )}
            {variables.some(
              (v) => (v.scope === 'panel' && v.target === id) || v.exclude?.includes(panel.id),
            ) ? (
              <p>Для удаления снимите привязки переменных.</p>
            ) : (
              <button onClick={() => setRemoving(true)}>Удалить панель</button>
            )}
            {removing && (
              <Confirm
                title="Удалить панель?"
                action="Удалить панель"
                onCancel={() => setRemoving(false)}
                onConfirm={() => {
                  change(
                    placePanel(
                      { ...definition, panels: panels.filter((p) => p !== panel) },
                      panel.id,
                    ),
                  );
                  setRemoving(false);
                }}
              >
                Панель {panel.id} и её локальные настройки будут удалены из черновика.
              </Confirm>
            )}
          </>
        ) : (
          <p>Выберите панель для настройки.</p>
        )}
      </aside>
    </div>
  );
}

function Size({
  cell,
  set,
  order,
  reorder,
}: {
  cell: DashboardLayout;
  set: (next: DashboardLayout) => void;
  order: number;
  reorder: (order: number) => void;
}) {
  const [empty, clear] = useState<keyof DashboardLayout | 'order'>();
  function field(key: keyof DashboardLayout | 'order', label: string, max: number) {
    const min = key === 'order' ? 0 : 1;
    const offset = key === 'x' || key === 'y' ? 1 : 0;
    const current = key === 'order' ? order : cell[key] + offset;
    return (
      <label>
        {label}
        <input
          type="number"
          min={min}
          max={max}
          value={empty === key ? '' : current}
          onBlur={() => clear(undefined)}
          onChange={(e) => {
            clear(e.target.value ? undefined : key);
            const value = e.target.valueAsNumber;
            if (!Number.isInteger(value) || value < min || value > max) return;
            if (key === 'order') reorder(value);
            else set({ ...cell, [key]: value - offset });
          }}
        />
      </label>
    );
  }
  return (
    <div className={css.size}>
      {field('x', 'Столбец', 13 - cell.w)}
      {field('y', 'Строка', 1000)}
      {field('w', 'Ширина', 12 - cell.x)}
      {field('h', 'Высота', 100)}
      {field('order', 'Порядок', 999)}
    </div>
  );
}
