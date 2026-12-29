import type { DashboardDraft } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import type { loadDraft } from '../api/draft';
import { graphText, outputs } from '../model/serialize';
import { Extract } from './Extract';
import { Graph } from './Graph';

type Props = {
  id: string;
  base?: Awaited<ReturnType<typeof loadDraft>>;
  reload: () => void;
  doc: DashboardDraft;
  raw: string;
  selected: string;
  select: (id: string) => void;
  invalid?: { text: string; message: string };
  change: (text: string) => void;
  update: (doc: DashboardDraft) => void;
};

export function Data({
  id,
  base,
  reload,
  doc,
  raw,
  selected,
  select,
  invalid,
  change,
  update,
}: Props) {
  const { definition } = doc;
  const panel = definition.panels.find((p) => p.id === selected);
  const choices = [
    ...outputs(definition.nodes).map((out) => ({ ...out, scope: 'shared' as const })),
    ...outputs(panel?.nodes).map((out) => ({ ...out, scope: 'local' as const })),
  ];
  const source = panel?.source;
  const current = choices.findIndex(
    (c) => c.scope === source?.scope && c.node === source.node && c.table === source.table,
  );
  return (
    <>
      <div className={styles.filters}>
        <label>
          Граф данных
          <select
            aria-label="Граф данных"
            disabled={!!invalid}
            value={selected}
            onChange={(e) => select(e.target.value)}
          >
            <option value="">Общий граф</option>
            {definition.panels.map((p) => (
              <option key={p.id} value={p.id}>
                Панель · {p.id}
              </option>
            ))}
          </select>
        </label>
        {panel?.static && <p>Для статической панели источник не нужен.</p>}
        {panel && !panel.static && (
          <label>
            Источник панели
            <select
              aria-label="Источник панели"
              disabled={!!panel.library && source?.scope === 'local'}
              value={source ? current : ''}
              onChange={(e) => {
                const next = e.target.value ? choices[Number(e.target.value)] : undefined;
                const panels = definition.panels.map((p) =>
                  p === panel
                    ? { ...p, source: next, visualization: next ? p.visualization : undefined }
                    : p,
                );
                update({ ...doc, definition: { ...definition, panels } });
              }}
            >
              <option
                disabled={!!panel.actions?.length || (!!panel.library && !!panel.visualization)}
                value=""
              >
                Без источника и визуализации
              </option>
              {source && current < 0 && (
                <option value="-1" disabled>
                  Нет выхода · {source.node} / {source.table}
                </option>
              )}
              {choices.map(({ node, table, scope }, i) => (
                <option key={i} value={i} disabled={!!panel.library && scope === 'local'}>
                  {scope === 'shared' ? 'Общий' : 'Локальный'} · {node} / {table}
                </option>
              ))}
            </select>
          </label>
        )}
        {!!panel?.actions?.length && (
          <p>Чтобы убрать источник, удалите действия панели в макете.</p>
        )}
      </div>
      {invalid && <p role="alert">{invalid.message}</p>}
      {!panel?.static && (
        <Graph
          linked={!!panel?.library}
          dashboard={base ? id : undefined}
          dashboardName={doc.name}
          key={selected}
          text={invalid?.text ?? (panel && !panel.nodes ? '[]' : graphText(raw, selected))}
          change={change}
        />
      )}
      {base && panel && !panel.library && source?.scope === 'local' && (
        <Extract
          key={'extract:' + panel.id + ':' + base.etag}
          id={id}
          base={base}
          panel={panel}
          reload={reload}
        />
      )}
    </>
  );
}
