import { useState } from 'react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { pageParams, type DatasetConsumer } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { routePattern } from '../../../shared/routes';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { readConsumers } from '../api/datasets';
import { Paging } from './Navigation';

const kinds = { dataset: 'Набор данных', report: 'Отчёт', dashboard: 'Дашборд' };

function validLink({ href, kind, id }: DatasetConsumer) {
  const pattern = routePattern(href);
  if (kind === 'dashboard') return pattern === '/dashboards/:id' && href === '/dashboards/' + id;
  return (
    pattern === (kind === 'dataset' ? '/datasets/:id' : '/reports/:id') && href.endsWith('/' + id)
  );
}

export function Dependencies({ id }: { id: string }) {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/datasets/' + id + '/consumers';
  const denied = state.failure?.path === path;
  const [page, setPage] = useState(1);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const result = useSourceQuery(['dataset-consumers', version, id, offset], !denied, (signal) =>
    readConsumers(id, limit, offset, signal),
  );
  if (denied) return <button onClick={() => clearFailure(path)}>Повторить загрузку</button>;
  if (result.error) return <Failure error={result.error} retry={() => result.refetch()} />;
  if (!result.data || result.isFetching) return <p role="status">Загружаем зависимости…</p>;
  const { items, total } = result.data;
  if (!total) return <p role="status">Нет доступных потребителей.</p>;
  const last = pageParams({ offset }, total).offset;
  if (last !== offset) setPage(last / limit + 1);
  return (
    <>
      <Paging page={page} total={total} setPage={setPage} />
      <table className={styles.list}>
        <thead>
          <tr>
            <th>Название</th>
            <th>Тип</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={item.kind + item.id}>
              <td>{validLink(item) ? <Link to={item.href}>{item.name}</Link> : item.name}</td>
              <td>{kinds[item.kind]}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}
