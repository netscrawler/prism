import '@fontsource-variable/inter';
import '@mantine/core/styles.css';
import { MantineProvider } from '@mantine/core';
import { useEffect } from 'react';
import { createRoot } from 'react-dom/client';
import { theme } from './app/theme';
import { gridRows, type Device } from './pages/dashboards/model/grid';
import { GridRows } from './pages/dashboards/ui/GridRows';
import css from './pages/dashboards/ui/Viewer.module.css';
import type { DashboardItems, DashboardResult } from './shared/api';
import { StaticPanel } from './shared/ui/StaticPanel';
import { Visualization } from './shared/ui/Visualization';
import styles from './snapshot.module.css';

const root = document.documentElement;
const board: DashboardResult = JSON.parse(document.getElementById('data')!.textContent!);
const device = root.dataset.device as Device;
const scheme = root.dataset.mantineColorScheme === 'light' ? 'light' : 'dark';

function panel(id: string) {
  const view = board.panels[id]!;
  return (
    <article key={id} className={css.panel}>
      <div className={css.heading}>
        <h3>{board.titles?.[id] || id}</h3>
      </div>
      {view.warning && <p>{view.warning}</p>}
      {view.static ? (
        <StaticPanel view={view.static} />
      ) : view.visualization ? (
        <Visualization view={view.visualization} />
      ) : (
        <p>{view.error || 'Нет данных'}</p>
      )}
    </article>
  );
}

function grid(items?: DashboardItems) {
  if (!items?.length) return null;
  const rows = gridRows(items, board.layout, device, board.responsive);
  if (!rows.some((row) => row.hasLayout))
    return rows.map(({ group, ids }) => (
      <section key={group?.id ?? ids[0]}>
        {group && <h3>{group.id}</h3>}
        <div className={css.grid}>{ids.map(panel)}</div>
      </section>
    ));
  return (
    <GridRows
      rows={rows}
      panel={panel}
      group={(group, content) => (
        <section>
          <h3>{group.id}</h3>
          {content}
        </section>
      )}
    />
  );
}

function Snapshot() {
  useEffect(() => {
    async function ready() {
      await Promise.all([
        document.fonts.ready,
        ...Array.from(document.images, (img) => img.decode()),
      ]);
      // Графики задают серии на первом кадре после монтирования.
      await new Promise(requestAnimationFrame);
      await new Promise(requestAnimationFrame);
      root.dataset.ready ??= 'yes';
    }
    void ready();
  }, []);
  return (
    <>
      <h1>{board.name}</h1>
      {grid(board.items)}
      {board.tabs?.map((tab) => (
        <section key={tab.id}>
          <h2>{tab.id}</h2>
          {grid(tab.items)}
        </section>
      ))}
    </>
  );
}

document.title = board.name;
window.addEventListener('error', () => {
  root.dataset.ready = 'error';
});
window.addEventListener('unhandledrejection', () => {
  root.dataset.ready = 'error';
});
const main = document.querySelector('main')!;
main.className = styles.page!;
createRoot(main).render(
  <MantineProvider theme={theme} forceColorScheme={scheme}>
    <Snapshot />
  </MantineProvider>,
);
