import { Tabs } from '@mantine/core';
import { useFullscreen, useHotkeys } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, ChevronRight, Maximize, Minimize, Tv } from 'lucide-react';
import { useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, useLocation } from 'react-router';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import {
  readError,
  viewDashboard,
  type DashboardItems,
  type DashboardResult,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { usePageError } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import { Failure } from '../../../shared/ui/Failure';
import { Visualization } from '../../../shared/ui/Visualization';
import css from './Viewer.module.css';

export function Viewer({ id, trail }: { id: string; trail: HTMLSpanElement | null }) {
  const { state } = useLocation();
  const { version, state: session, clearFailure } = useSessionState();
  const path = '/api/v1/dashboards/' + id + '/view';
  const denied = session.failure?.path === path;
  const { data, error, refetch } = useSourceQuery(
    ['dashboard', version, id],
    !denied,
    async (signal) => {
      const result = await viewDashboard({ path: { id }, body: {}, signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
  );
  usePageError(error, denied);
  const back = (
    <Link to="/dashboards" state={state}>
      <ArrowLeft size={15} aria-hidden />К дашбордам
    </Link>
  );
  if (denied || error || !data)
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
  return (
    <>
      {trail &&
        createPortal(
          <>
            Дашборды <ChevronRight size={13} aria-hidden /> {data.name}
          </>,
          trail,
        )}
      <Board result={data} back={back} />
    </>
  );
}

type Selection = { tv: boolean; tab: string | null; groups: Map<string, boolean> };

function Board({ result, back }: { result: DashboardResult; back: React.ReactNode }) {
  const { ref, toggle, fullscreen } = useFullscreen<HTMLElement>();
  const [unavailable, setUnavailable] = useState(false);
  const { name, items, tabs, panels } = result;
  const { version } = useSessionState();
  const { pathname, key } = useLocation();
  const client = useQueryClient();
  const entry = ['dashboard-selection', version, pathname, key];
  const [saved] = useState(() => client.getQueryData<Selection>(entry));
  const [tv, setTv] = useState(saved?.tv ?? false);
  const [tab, setTab] = useState(tabs.find((t) => t.id === saved?.tab)?.id ?? tabs[0]?.id ?? null);
  const [groups, setGroups] = useState(() => saved?.groups ?? new Map<string, boolean>());
  useBeforeSessionCheck(() => client.setQueryData(entry, { tv, tab, groups }));
  function toggleGroup(id: string, open: boolean) {
    setGroups((prev) => (prev.get(id) === open ? prev : new Map(prev).set(id, open)));
  }
  const tvButton = useRef<HTMLButtonElement>(null);
  function exitTv() {
    setTv(false);
    tvButton.current?.focus();
  }
  useHotkeys(tv ? [['Escape', exitTv]] : []);
  const FullscreenIcon = fullscreen ? Minimize : Maximize;
  const grid = { panels, groups, toggleGroup };
  return (
    <section ref={ref} className={css.viewer} data-tv={tv || undefined}>
      <ActionBar>
        {!tv && back}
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
        <button ref={tvButton} onClick={() => setTv(!tv)}>
          <Tv size={15} aria-hidden />
          {tv ? 'Выйти из режима телевизора' : 'Режим телевизора'}
        </button>
      </ActionBar>
      {unavailable && !tv && <p role="alert">Полноэкранный режим недоступен в этом браузере.</p>}
      <h2>{name}</h2>
      {(!!items.length || !tabs.length) && <Grid items={items} {...grid} />}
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
  panels,
  groups,
  toggleGroup,
}: {
  items: DashboardItems;
  panels: DashboardResult['panels'];
  groups: Selection['groups'];
  toggleGroup: (id: string, open: boolean) => void;
}) {
  function panel(id: string) {
    const result = panels[id];
    return (
      <article className={css.panel} key={id}>
        <h3>{id}</h3>
        {result?.warning && <p role="status">{result.warning}</p>}
        {result?.error ? (
          <p role="alert">{result.error}</p>
        ) : result?.visualization ? (
          <Visualization view={result.visualization} data={result.data} />
        ) : (
          <p role="status">Нет данных</p>
        )}
      </article>
    );
  }
  if (!items.length) return <p role="status">Нет панелей.</p>;
  return (
    <div className={css.grid}>
      {items.map(({ group, panel: id }) =>
        group ? (
          <details
            className={css.group}
            key={'group:' + group.id}
            open={groups.get(group.id) ?? !group.collapsed}
            onToggle={(event) => toggleGroup(group.id, event.currentTarget.open)}
          >
            <summary>{group.id}</summary>
            <div className={css.grid}>{group.panels.map(panel)}</div>
          </details>
        ) : (
          panel(id!)
        ),
      )}
    </div>
  );
}
