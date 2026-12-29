import { parameterTypes } from '../../../features/report-parameters';
import { CircleCheck, FilePenLine, TriangleAlert } from 'lucide-react';
import type { DatasetDetail, DatasetGraph } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import css from './Datasets.module.css';

export function Overview({ item }: { item: DatasetDetail }) {
  const Icon = item.published ? CircleCheck : FilePenLine;
  const updated = item.last_updated_at;
  const noSize = updated ? 'Размер неизвестен' : 'Нет сохранённых данных';
  return (
    <>
      {item.refresh_failed && (
        <p className={css.warning} role="status">
          <TriangleAlert size={15} aria-hidden /> Ошибка обновления данных.
        </p>
      )}
      <dl className={styles.values}>
        <dt>Описание</dt>
        <dd>{item.description || 'Нет описания'}</dd>
        <dt>Состояние</dt>
        <dd>
          <Icon aria-hidden size={15} /> {item.published ? 'Опубликован' : 'Черновик'}
        </dd>
        <dt>Объём</dt>
        <dd>
          {item.size_bytes === undefined ? noSize : item.size_bytes.toLocaleString('ru-RU') + ' Б'}
        </dd>
        <dt>Последнее обновление</dt>
        <dd>
          {updated ? (
            <time dateTime={updated}>
              {new Date(updated).toLocaleString('ru-RU', { dateStyle: 'short', timeStyle: 'long' })}
            </time>
          ) : (
            '—'
          )}
        </dd>
      </dl>
    </>
  );
}

export function Parameters({ graph }: { graph?: DatasetGraph }) {
  if (!graph?.parameters?.length) return <p>Параметры не заданы.</p>;
  return (
    <table className={styles.list}>
      <thead>
        <tr>
          <th>Имя</th>
          <th>Тип</th>
          <th>Обязательный</th>
        </tr>
      </thead>
      <tbody>
        {graph.parameters.map((param) => (
          <tr key={param.name}>
            <td>
              <code>{param.name}</code>
            </td>
            <td>{parameterTypes[param.type]}</td>
            <td>{param.required ? 'Да' : 'Нет'}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function ReadonlyGraph({ graph }: { graph?: DatasetGraph }) {
  if (!graph?.nodes.length) return <p>Нет доступных узлов.</p>;
  return (
    <>
      <h3>Узлы</h3>
      <table className={styles.list}>
        <thead>
          <tr>
            <th>Узел</th>
            <th>Компонент</th>
            <th>Входы</th>
          </tr>
        </thead>
        <tbody>
          {graph.nodes.map((node) => (
            <tr key={node.id}>
              <td>{node.id}</td>
              <td>{node.component}</td>
              <td>{node.inputs?.join(', ') || '—'}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <h3>Выходные таблицы</h3>
      {graph.outputs.map((output) => (
        <p key={output.table}>
          {output.node} → {output.table}{' '}
          {output.columns?.map((column) => column.name + ' (' + column.type + ')').join(', ')}
        </p>
      ))}
    </>
  );
}
