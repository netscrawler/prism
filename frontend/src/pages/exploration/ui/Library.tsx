import { useState } from 'react';
import {
  listExplorationSqlLibrary,
  saveExplorationSql,
  readError,
  type ExplorationSqlEntry,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import css from './Exploration.module.css';

export function Library({
  account,
  query,
  selected,
  insert,
  open,
}: {
  account: string;
  query: Omit<ExplorationSqlEntry, 'type' | 'name'>;
  selected: () => string;
  insert: (text: string) => void;
  open: (entry: ExplorationSqlEntry) => void;
}) {
  const [visible, setVisible] = useState(false);
  const [name, setName] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const library = useSourceQuery(['exploration', account, 'library'], visible, async (signal) => {
    const result = await listExplorationSqlLibrary({ signal });
    if (!result.data) throw readError(result);
    return result.data;
  });
  async function save(type: ExplorationSqlEntry['type']) {
    const fields = type === 'snippet' ? { sql: selected() } : query;
    if (!fields.sql.trim()) return setError('Выделите фрагмент SQL в редакторе.');
    setSaving(true);
    setError('');
    try {
      const result = await saveExplorationSql({ body: { ...fields, name: name.trim(), type } });
      if (!result.data) throw readError(result);
      setName('');
      await library.refetch();
    } catch {
      setError('Не удалось сохранить SQL. Проверьте название и текст.');
    } finally {
      setSaving(false);
    }
  }
  return (
    <div className={css.library}>
      <button type="button" aria-expanded={visible} onClick={() => setVisible(!visible)}>
        Библиотека SQL
      </button>
      {visible && (
        <section aria-label="Библиотека SQL">
          <div className={css.fields}>
            <label>
              Название
              <input
                value={name}
                disabled={saving}
                onChange={(event) => setName(event.target.value)}
              />
            </label>
            <button
              type="button"
              disabled={
                saving ||
                !name.trim() ||
                !query.sql.trim() ||
                (query.kind === 'postgres' && !query.connection?.trim())
              }
              onClick={() => save('query')}
            >
              Сохранить запрос
            </button>
            <button type="button" disabled={saving || !name.trim()} onClick={() => save('snippet')}>
              Сохранить фрагмент
            </button>
          </div>
          {error && <p role="alert">{error}</p>}
          {library.isFetching ? (
            <p role="status">Загружаем библиотеку…</p>
          ) : library.error ? (
            <p role="alert">
              Не удалось загрузить библиотеку.{' '}
              <button onClick={() => library.refetch()}>Повторить</button>
            </p>
          ) : !library.data?.length ? (
            <p>Библиотека пуста.</p>
          ) : (
            <ul className={css.entries}>
              {library.data.map((item, index) => (
                <li key={index}>
                  <div>
                    <strong>{item.name}</strong> ·{' '}
                    {item.type === 'snippet' ? 'Фрагмент' : item.connection || 'DuckDB'}
                    <code>{item.sql}</code>
                  </div>
                  {item.type === 'snippet' ? (
                    <button
                      onClick={() => {
                        insert(item.sql);
                        setVisible(false);
                      }}
                    >
                      Вставить
                    </button>
                  ) : (
                    <button onClick={() => open(item)}>Открыть</button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
    </div>
  );
}
