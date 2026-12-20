import {
  CircleAlert,
  CircleCheck,
  CircleMinus,
  CircleX,
  SkipForward,
  TriangleAlert,
} from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { runInstant, runReason } from '../../../entities/run';
import {
  getReportVersion,
  readError,
  type RunFullDetail,
  type RunJournalNode,
} from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from './Timeline.module.css';

const states = {
  succeeded: [CircleCheck, 'Выполнен', 'good'],
  failed: [CircleX, 'Ошибка', 'bad'],
  warned: [TriangleAlert, 'Предупреждение', 'warn'],
  skipped: [SkipForward, 'Пропущен', 'second'],
  pruned: [CircleMinus, 'Исключён', 'second'],
  cancelled: [CircleAlert, 'Отменён', 'second'],
} as const;

function status(node: RunJournalNode) {
  const [Icon, label, color] = states[node.state];
  return (
    <span style={{ color: 'var(--' + color + ')' }}>
      <Icon size={14} aria-hidden /> {label}
    </span>
  );
}

export function Timeline({ run }: { run: RunFullDetail }) {
  const [table, setTable] = useState(false);
  const [selected, select] = useState('');
  const current = run.nodes.find((n) => n.node_id === selected) ?? run.nodes[0];
  if (!current) return null;
  let first = Infinity;
  let last = -Infinity;
  for (const node of run.nodes) {
    if (!node.started_at) continue;
    const start = Date.parse(node.started_at);
    first = Math.min(first, start);
    last = Math.max(last, start + node.duration_ms);
  }
  const span = last - first;
  return (
    <section className={styles.timeline} aria-label="Выполнение узлов">
      <div className={styles.tools}>
        <h3>Узлы</h3>
        <button aria-pressed={!table} onClick={() => setTable(false)}>
          Шкала
        </button>
        <button aria-pressed={table} onClick={() => setTable(true)}>
          Таблица
        </button>
      </div>
      {table ? (
        <div className={styles.scroll}>
          <table>
            <thead>
              <tr>
                <th>Узел</th>
                <th>Компонент</th>
                <th>Состояние</th>
                <th>Начало</th>
                <th>Длительность</th>
              </tr>
            </thead>
            <tbody>
              {run.nodes.map((node) => (
                <tr
                  key={node.node_id}
                  aria-current={node === current}
                  onClick={() => select(node.node_id)}
                >
                  <td>
                    <button aria-pressed={node === current}>{node.node_id}</button>
                  </td>
                  <td>{node.component}</td>
                  <td>{status(node)}</td>
                  <td>{node.started_at ? runInstant(node.started_at) : '—'}</td>
                  <td>{node.duration_ms.toLocaleString('ru-RU')} мс</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <>
          <div className={styles.row} aria-hidden>
            <span>Узел</span>
            <span className={styles.axis}>
              {span > 0 && (
                <>
                  <span>0 мс</span>
                  <span>{(span / 2).toLocaleString('ru-RU')} мс</span>
                  <span>{span.toLocaleString('ru-RU')} мс</span>
                </>
              )}
            </span>
            <span>Строк</span>
            <span>Время</span>
          </div>
          {run.nodes.map((node) => {
            const color = node.component.startsWith('src.')
              ? 'sky'
              : node.component.startsWith('snk.')
                ? 'orange'
                : 'second';
            return (
              <button
                key={node.node_id}
                className={styles.row}
                aria-pressed={node === current}
                onClick={() => select(node.node_id)}
              >
                <span className={styles.name}>
                  <code>{node.node_id}</code>
                  {status(node)}
                </span>
                <span className={styles.track}>
                  {node.started_at && node.duration_ms > 0 && (
                    <span
                      style={{
                        marginLeft: ((Date.parse(node.started_at) - first) / span) * 100 + '%',
                        width: (node.duration_ms / span) * 100 + '%',
                        background: 'var(--' + color + ')',
                      }}
                    />
                  )}
                </span>
                <span>
                  {node.tables?.length
                    ? node.tables.reduce((rows, t) => rows + t.rows, 0).toLocaleString('ru-RU')
                    : '—'}
                </span>
                <span>{node.duration_ms.toLocaleString('ru-RU')} мс</span>
              </button>
            );
          })}
        </>
      )}
      <div className={styles.summary} aria-live="polite">
        <code>{current.node_id}</code>
        <span>{current.component}</span>
        {current.tables?.map((t) => (
          <span key={t.name}>
            {t.name} · строк {t.rows.toLocaleString('ru-RU')}
          </span>
        ))}
        {current.artifacts?.map((a, i) => (
          <span key={i}>
            {a.name} · {a.size.toLocaleString('ru-RU')} Б
          </span>
        ))}
        {current.code && <code>{current.code}</code>}
        {current.message ?? (current.code && runReason(current.code))}
      </div>
      <SchemaLinks
        key={[run.report_id, run.report_version, current.node_id].join('/')}
        id={run.report_id}
        version={run.report_version}
        node={current.node_id}
      />
    </section>
  );
}

function SchemaLinks({
  id,
  version,
  node,
}: {
  id: string | null;
  version: number | null;
  node: string;
}) {
  const navigate = useNavigate();
  const active = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<{ message: string; requestId?: string | null }>();
  useLayoutEffect(() => () => active.current?.abort(), []);
  if (!id) return <p>Схема недоступна. Нет ссылки на отчёт.</p>;

  async function open(id: string, version: number) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setFailure(undefined);
    const { signal } = controller;
    const result = await getReportVersion({
      path: { id, version },
      signal,
      cache: 'no-store',
    }).catch(() => undefined);
    const data = result?.data;
    if (signal.aborted) return;
    active.current = null;
    setBusy(false);
    if (
      data?.version !== version ||
      !Array.isArray(data.dsl?.nodes) ||
      !data.dsl.nodes.some((n) => n?.id === node)
    ) {
      setFailure(
        data
          ? { message: 'Узел или версия схемы недоступны.' }
          : readError(result ?? { error: undefined }),
      );
      return;
    }
    const path = linkTo('/reports/:id/versions/:version', { id, version: String(version) });
    void navigate(path + '?' + new URLSearchParams({ node_id: node }));
  }
  return (
    <div className={styles.tools}>
      {version !== null && version > 0 ? (
        <button disabled={busy} onClick={() => void open(id, version)}>
          {busy ? 'Проверяем версию…' : 'Открыть узел'}
        </button>
      ) : (
        <span>Схема запуска недоступна. Версия не сохранена.</span>
      )}
      <Link to={linkTo('/reports/:id/edit', { id })}>Текущая схема</Link>
      {failure && <span role="alert">{failure.message}</span>}
      {failure?.requestId && <RequestId requestId={failure.requestId} />}
    </div>
  );
}
