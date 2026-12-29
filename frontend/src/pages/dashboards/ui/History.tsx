import { DashboardLinks } from './DashboardLinks';
import { findNodeAtLocation } from 'jsonc-parser';
import { Fragment, useState } from 'react';
import { parseSource, reviewReport } from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import {
  compareDashboardPublications,
  listDashboardPublications,
  pages,
  readError,
  type DashboardPublicationMetadata,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { changeValue } from './Conflict';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';

type Props = {
  id: string;
  reload: () => void;
  rollback?: (version: number) => void;
  blocked: boolean;
};
type Pair = { from: number; to: number };

export function History({ id, reload, rollback, blocked }: Props) {
  const { version } = useSessionState();
  const [pair, setPair] = useState<Pair>();
  const history = useSourceQuery(['dashboard-history', version, id], true, (signal) =>
    pages<DashboardPublicationMetadata>((query) =>
      listDashboardPublications({ path: { id }, query, signal }),
    ),
  );
  if (history.error)
    return <Failure error={history.error} onUnavailable={reload} retry={() => history.refetch()} />;
  if (!history.data) return <p role="status">Загружаем публикации…</p>;
  const versions = history.data;
  if (!versions.length) return <p role="status">Нет опубликованных версий.</p>;
  const options = versions.map(({ version }) => (
    <option key={version} value={version}>
      {version}
    </option>
  ));
  return (
    <section>
      {rollback && <DashboardLinks id={id} blocked={blocked} />}
      {versions.length > 1 && (
        <form
          className={styles.filters}
          onSubmit={(event) => {
            event.preventDefault();
            const form = new FormData(event.currentTarget);
            setPair({ from: Number(form.get('from')), to: Number(form.get('to')) });
          }}
        >
          <label>
            Было
            <select name="from" defaultValue={versions[1]!.version}>
              {options}
            </select>
          </label>
          <label>
            Стало<select name="to">{options}</select>
          </label>
          <button>Сравнить</button>
        </form>
      )}
      {pair && <Changes id={id} pair={pair} reload={reload} />}
      <dl className={styles.values}>
        {versions.map((item) => (
          <Fragment key={item.version}>
            <dt>
              № {item.version} · {item.name}
            </dt>
            <dd>
              <time dateTime={item.published_at}>
                {new Date(item.published_at).toLocaleString('ru-RU')}
              </time>
              <p>Автор — {item.author_id}</p>
              {rollback && (
                <button disabled={blocked} onClick={() => rollback(item.version)}>
                  Восстановить версию {item.version}
                </button>
              )}
            </dd>
          </Fragment>
        ))}
      </dl>
    </section>
  );
}

function Changes({ id, pair, reload }: { id: string; pair: Pair; reload: () => void }) {
  const { version } = useSessionState();
  const query = useSourceQuery(['dashboard-compare', version, id, pair], true, async (signal) => {
    const result = await compareDashboardPublications({
      path: { id },
      query: pair,
      signal,
      parseAs: 'stream',
    });
    if (!result.response?.ok) throw readError(result);
    const text = await result.response.text();
    const root = parseSource(text);
    function snapshot(key: 'from' | 'to') {
      const node = findNodeAtLocation(root, [key]);
      if (!node || findNodeAtLocation(node, ['version'])?.value !== pair[key])
        throw new Error('Не удалось проверить версии.');
      return text.slice(node.offset, node.offset + node.length);
    }
    return reviewReport(snapshot('from'), snapshot('to')).fields.filter(
      (field) => !['version', 'author_id', 'published_at'].includes(field.label),
    );
  });
  if (query.error)
    return <Failure error={query.error} onUnavailable={reload} retry={() => query.refetch()} />;
  if (!query.data) return <p role="status">Сравниваем версии…</p>;
  if (!query.data.length) return <p role="status">Различий нет.</p>;
  return (
    <table className={styles.list} aria-label="Сравнение версий">
      <thead>
        <tr>
          <th>Поле</th>
          <th>Было · {pair.from}</th>
          <th>Стало · {pair.to}</th>
        </tr>
      </thead>
      <tbody>
        {query.data.map((field) => (
          <tr key={field.key}>
            <th scope="row">{field.label}</th>
            <td>{changeValue(field.label, field.before)}</td>
            <td>{changeValue(field.label, field.local)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
