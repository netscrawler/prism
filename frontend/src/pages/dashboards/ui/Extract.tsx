import { useSessionState } from '../../../entities/session';
import { useMutation, useQuery, useQueryClient, skipToken } from '@tanstack/react-query';
import { useState } from 'react';
import type { DatasetColumn } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import type { loadDraft } from '../api/draft';
import { extractPanel, publish, replace, type Extraction } from '../api/extract';
import type { Panel } from '../model/grid';

type Props = {
  id: string;
  base: Awaited<ReturnType<typeof loadDraft>>;
  panel: Panel;
  reload: () => void;
};
const types = {
  string: 'Строка',
  integer: 'Целое',
  number: 'Число',
  boolean: 'Логический',
  date: 'Дата',
  datetime: 'Дата и время',
  duration: 'Длительность',
};
const empty: DatasetColumn = { name: '', type: 'string' };

export function Extract({ id, base, panel, reload }: Props) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const key = ['dashboard-extraction', version, id, base.etag, panel.id];
  const { data: draft } = useQuery<Extraction | null>({ queryKey: key, queryFn: skipToken });
  const publication = draft?.version;
  const [name, setName] = useState(base.doc.name + ' · ' + panel.id);
  const [columns, setColumns] = useState([empty]);
  const write = useMutation({
    mutationKey: ['dashboard-command', id],
    retry: false,
    mutationFn: async () => {
      if (draft && publication) {
        await replace(id, base, panel, draft.datasetId, publication);
        reload();
        return;
      }
      const next = draft
        ? { ...draft, version: await publish(draft) }
        : await extractPanel(base, panel, name, columns);
      client.setQueryData(key, next);
    },
  });
  const conflict = draft && write.error && 'status' in write.error && write.error.status === 409;
  function change(index: number, column: DatasetColumn) {
    setColumns(columns.map((c, i) => (i === index ? column : c)));
  }
  return (
    <details open={draft !== undefined}>
      <summary>Вынести в набор данных</summary>
      {draft ? (
        <p>
          <a
            href={linkTo('/datasets/:id/access', { id: draft.datasetId })}
            target="_blank"
            rel="noopener noreferrer"
          >
            {draft.name}
          </a>
          {publication
            ? ' · Версия ' +
              publication +
              '. Проверим таблицу запросом. При успехе заменим локальные узлы в черновике. Для просмотра потребуется разрешить дашборду доступ к набору.'
            : ' · При необходимости согласуйте подключения в новой вкладке. Опубликуйте набор здесь.'}
        </p>
      ) : (
        <>
          <div className={styles.filters}>
            <label>
              Название набора
              <input value={name} onChange={(e) => setName(e.target.value)} />
            </label>
          </div>
          <strong>Колонки таблицы {panel.source?.table}</strong>
          {columns.map((column, i) => (
            <div key={i} className={styles.filters}>
              <label>
                Колонка {i + 1}
                <input
                  value={column.name}
                  onChange={(e) => change(i, { ...column, name: e.target.value })}
                />
              </label>
              <label>
                Тип колонки {i + 1}
                <select
                  value={column.type}
                  onChange={(e) =>
                    change(i, { ...column, type: e.target.value as DatasetColumn['type'] })
                  }
                >
                  {Object.entries(types).map(([type, title]) => (
                    <option key={type} value={type}>
                      {title}
                    </option>
                  ))}
                </select>
              </label>
              {columns.length > 1 && (
                <button
                  aria-label={'Удалить колонку ' + (i + 1)}
                  onClick={() => setColumns(columns.filter((_, index) => index !== i))}
                >
                  Удалить
                </button>
              )}
            </div>
          ))}
        </>
      )}
      {write.error && <Failure error={write.error} />}
      <div className={styles.row}>
        {!draft && (
          <button onClick={() => setColumns([...columns, empty])}>Добавить колонку</button>
        )}
        {draft && (
          <button
            onClick={() => {
              write.reset();
              client.setQueryData(key, null);
            }}
          >
            Начать заново
          </button>
        )}
        {conflict && publication ? (
          <button onClick={reload}>Перечитать дашборд</button>
        ) : (
          !conflict && (
            <button
              disabled={
                write.isPending || (!draft && (!name.trim() || columns.some((c) => !c.name.trim())))
              }
              onClick={() => write.mutate()}
            >
              {write.isPending
                ? 'Сохраняем…'
                : publication
                  ? 'Заменить локальный граф'
                  : draft
                    ? 'Опубликовать набор'
                    : 'Создать набор'}
            </button>
          )
        )}
      </div>
    </details>
  );
}
