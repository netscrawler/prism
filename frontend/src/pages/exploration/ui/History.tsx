import { useState } from 'react';
import { useDebouncedValue } from '@mantine/hooks';
import { listExplorationHistory, readError, type ExplorationExecution } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { preserveNumber } from '../model/numbers';
import { Comparison } from './Comparison';
import css from './Exploration.module.css';

const status = {
  success: 'Выполнено',
  failed: 'Ошибка',
  canceled: 'Отменено',
  timeout: 'Время истекло',
};
const errors = {
  '': '',
  execution_failed: 'Не удалось выполнить запрос',
  not_found: 'Источник недоступен',
  limit: 'Превышен лимит',
  canceled: '',
  timeout: '',
};

function sourceName(item: ExplorationExecution) {
  if (item.kind === 'file') return item.table === 'tsv' ? 'Вставка из Excel' : 'Файл';
  if (item.kind === 'dataset') return 'Набор данных';
  if (item.kind === 'run') return 'Запуск отчёта';
  if (item.kind === 'dashboard') return 'Панель дашборда';
  return item.connection || 'DuckDB';
}

export function History({
  account,
  busy,
  repeat,
}: {
  account: string;
  busy: boolean;
  repeat: (entry: ExplorationExecution) => void;
}) {
  const [pair, setPair] = useState<ExplorationExecution[]>([]);
  const [base, target] = pair;
  const [search, setSearch] = useState('');
  const [q] = useDebouncedValue(search, 250);
  const history = useSourceQuery(
    ['exploration', account, 'history', q],
    q === search,
    async (signal) => {
      const result = await listExplorationHistory({
        query: { q: q || undefined },
        signal,
        parseAs: 'stream',
      });
      if (!result.response?.ok) throw readError(result);
      return JSON.parse(await result.response.text(), preserveNumber) as ExplorationExecution[];
    },
  );
  function choice(item: ExplorationExecution) {
    const selected = pair.findIndex((entry) => entry.id === item.id);
    if (selected !== -1)
      return (
        <button onClick={() => setPair(pair.filter((entry) => entry.id !== item.id))}>
          {selected === 0 ? 'Убрать базу' : 'Убрать из сравнения'}
        </button>
      );
    return (
      <button onClick={() => setPair(base ? [base, item] : [item])}>
        {base ? 'Сравнить' : 'Выбрать базой'}
      </button>
    );
  }
  return (
    <section aria-label="История" className={css.history}>
      <label>
        Поиск в истории
        <input
          value={search}
          maxLength={200}
          placeholder="SQL, подключение, схема или таблица"
          onChange={(event) => setSearch(event.target.value)}
        />
      </label>
      {q !== search || history.isFetching ? (
        <p role="status">Загружаем историю…</p>
      ) : history.error ? (
        <p role="alert">
          Не удалось загрузить историю. <button onClick={() => history.refetch()}>Повторить</button>
        </p>
      ) : !history.data?.length ? (
        <p>Нет выполнений.</p>
      ) : (
        <ul className={css.entries}>
          {history.data.map((item) => (
            <li key={item.id}>
              <div>
                <strong>{sourceName(item)}</strong> ·{' '}
                {new Date(item.started_at).toLocaleString('ru-RU')} · {status[item.status]}{' '}
                {errors[item.error_code]}
                <code>
                  {item.sql ||
                    [
                      item.dataset_id ?? item.run_id ?? item.dashboard_id ?? item.schema,
                      item.table,
                      item.repeat?.value,
                    ]
                      .filter((v) => v !== undefined && v !== '')
                      .join(' · ')}
                </code>
                {Object.entries(item.dataset_params ?? item.filters ?? item.params ?? {}).map(
                  ([name, value]) => (
                    <code key={name}>
                      {name} = {typeof value === 'string' ? value : JSON.stringify(value)}
                    </code>
                  ),
                )}
                <small>
                  {item.duration_ms} мс · Строки {item.rows}
                  {item.row_limit && <> · Лимит {item.row_limit}</>} · Объём {item.bytes} Б
                </small>
              </div>
              {item.available && choice(item)}
              <button disabled={busy} onClick={() => repeat(item)}>
                Повторить запуск
              </button>
            </li>
          ))}
        </ul>
      )}
      {base && (
        <div className={css.bar}>
          <span>
            {pair.map((entry, i) => (
              <span key={entry.id}>
                {i ? 'Сравнение' : 'База'} · {sourceName(entry)} ·{' '}
                {new Date(entry.started_at).toLocaleString('ru-RU')} ·{' '}
                {entry.table || entry.id.slice(-8)}
                <br />
              </span>
            ))}
            {!target && 'Выберите второе выполнение в истории.'}
          </span>
          <button onClick={() => setPair([])}>Сбросить выбор</button>
        </div>
      )}
      {base && target && <Comparison account={account} base={base.id} target={target.id} />}
    </section>
  );
}
