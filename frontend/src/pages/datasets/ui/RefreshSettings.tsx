import { useDatasetSource, usePublishedDatasets } from '../../../features/dataset-source';
import { Failure } from '../../../shared/ui/Failure';
import { useSessionState } from '../../../entities/session';
import { getDictionaries, readError } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import styles from '../../../shared/ui/Resource.module.css';
import {
  patch,
  refreshIssue,
  replaceRows,
  rowsText,
  type Definition,
  type Edit,
} from '../model/refresh';
import css from './RefreshSettings.module.css';

type Props = { text: string; onCommit: (text: string) => void };
type Update = (...edits: Edit[]) => void;
const material = 'materialization';
function NumberField({
  label,
  value,
  onChange,
}: {
  label: string;
  value?: number;
  onChange: (value?: number) => void;
}) {
  return (
    <label>
      {label}
      <input
        type="number"
        min="1"
        max="2147483647"
        value={value ?? ''}
        onChange={(e) => onChange(e.target.value === '' ? undefined : e.target.valueAsNumber)}
      />
    </label>
  );
}

export function RefreshSettings({ text, onCommit }: Props) {
  const definition: Definition = JSON.parse(text);
  const { cache, materialization: m } = definition;
  const mode = cache ? 'cache' : m ? material : 'live';
  const active = cache ?? m;
  const update: Update = (...edits) => onCommit(patch(text, ...edits));
  const issue = refreshIssue(text);
  function switchMode(next: string) {
    if (next === 'live')
      update(
        [['cache'], undefined],
        [[material], undefined],
        [['retention'], undefined],
        [['storage_connection'], undefined],
      );
    else
      update(
        [[mode], undefined],
        [[next], next === 'cache' ? { ttl_seconds: 300 } : { combinations: [{}] }],
      );
  }
  return (
    <div className={css.settings}>
      <h3>Получение данных</h3>
      <div className={styles.filters}>
        <label>
          Режим
          <select value={mode} onChange={(e) => switchMode(e.target.value)}>
            <option value="live">На лету</option>
            <option value="cache">Кеширование</option>
            <option value={material}>Материализация</option>
          </select>
        </label>
        {cache && (
          <NumberField
            label="TTL, с"
            value={cache.ttl_seconds}
            onChange={(value) => update([['cache', 'ttl_seconds'], value])}
          />
        )}
        {active && (
          <label>
            При сбое
            <select
              value={active.on_error ?? 'block'}
              onChange={(e) =>
                update([[mode, 'on_error'], e.target.value], [[mode, 'max_age_seconds'], undefined])
              }
            >
              <option value="block">Блокировать выдачу</option>
              <option value="last_success">Последний успех</option>
            </select>
          </label>
        )}
        {active?.on_error === 'last_success' && (
          <NumberField
            label="Предельный возраст, с"
            value={active.max_age_seconds}
            onChange={(value) => update([[mode, 'max_age_seconds'], value])}
          />
        )}
      </div>
      {active && <Storage definition={definition} update={update} />}
      {m && (
        <>
          <h3>Расписание и комбинации</h3>
          <Combinations definition={definition} update={update} text={text} onCommit={onCommit} />
          <h3>Загрузка по выходам</h3>
          <Strategies definition={definition} update={update} />
        </>
      )}
      {issue && <p className={css.issue}>{issue}</p>}
    </div>
  );
}

type Fields = { definition: Definition; update: Update };
function Storage({ definition: { storage_connection: connection, retention }, update }: Fields) {
  const { version } = useSessionState();
  const {
    data = [],
    error,
    refetch,
    isFetching,
  } = useSourceQuery(['dataset-storage', version], true, async (signal) => {
    const result = await getDictionaries({ signal });
    if (!result.data) throw readError(result);
    return result.data.connections
      .filter((c) => c.kind === 'postgres' && c.scope !== 'report')
      .map((c) => c.name);
  });
  function limit(field: string, value?: number) {
    const next = { ...retention, [field]: value };
    update([
      ['retention'],
      next.max_versions === undefined && next.max_age_seconds === undefined ? undefined : next,
    ]);
  }
  return (
    <>
      <h3>Хранение и история</h3>
      <div className={styles.filters}>
        <label>
          Хранилище
          <select
            value={connection ?? ''}
            onChange={(e) => update([['storage_connection'], e.target.value || undefined])}
          >
            <option value="">Локальный Parquet</option>
            {connection && !data.includes(connection) && (
              <option value={connection}>
                {connection} · {isFetching ? 'загрузка' : 'нет в списке'}
              </option>
            )}
            {data.map((name) => (
              <option key={name} value={name}>
                PostgreSQL · {name}
              </option>
            ))}
          </select>
        </label>
        <NumberField
          label="Максимум версий"
          value={retention?.max_versions}
          onChange={(v) => limit('max_versions', v)}
        />
        <NumberField
          label="Срок хранения, с"
          value={retention?.max_age_seconds}
          onChange={(v) => limit('max_age_seconds', v)}
        />
      </div>
      {error && (
        <p role="alert">
          {error.message}{' '}
          <button onClick={() => void refetch()}>Повторить загрузку подключений</button>
        </p>
      )}
      {connection && (
        <p>
          Для записи в PostgreSQL нужны разрешение владельца или администратора и{' '}
          <code>read_only=false</code>.
        </p>
      )}
      <p>
        Пустые поля не ограничивают историю. Текущая версия входит в лимит и сохраняется всегда.
      </p>
    </>
  );
}

function Combinations({ text, onCommit, definition, update }: Props & Fields) {
  const m = definition.materialization!;
  const source = m.dictionary ? 'dictionary' : m.dataset ? 'dataset' : 'combinations';
  const table = m.dictionary ?? m.dataset;
  const rows = m.dictionary ? [material, source, 'rows'] : [material, source];
  function changeSource(next: string) {
    const value =
      next === 'dataset'
        ? { dataset_id: '', table: '', columns: {} }
        : next === 'dictionary'
          ? { columns: {}, rows: [{}] }
          : [{}];
    update([[material, source], undefined], [[material, next], value]);
  }
  const params = (definition.parameters ?? []).map((p) => String(p.name ?? '')).filter(Boolean);
  return (
    <>
      <div className={styles.filters}>
        <label>
          Расписание cron
          <input
            placeholder="Только вручную"
            value={m.cron ?? ''}
            onChange={(e) => update([[material, 'cron'], e.target.value || undefined])}
          />
        </label>
        <label>
          Источник комбинаций
          <select value={source} onChange={(e) => changeSource(e.target.value)}>
            <option value="combinations">Явные значения или умолчания</option>
            <option value="dictionary">Встроенный справочник</option>
            <option value="dataset">Другой набор данных</option>
          </select>
        </label>
      </div>
      <p>
        Для автоматического обновления укажите пять полей cron в часовом поясе приложения, например{' '}
        <code>0 6 * * *</code>.
      </p>
      {m.dataset ? (
        <CombinationSource dataset={m.dataset} update={update} />
      ) : (
        <>
          <label className={css.rows}>
            {m.dictionary ? 'Строки справочника' : 'Комбинации параметров'} (JSON)
            <textarea
              rows={3}
              spellCheck={false}
              value={rowsText(text, rows)}
              onChange={(e) => onCommit(replaceRows(text, rows, e.target.value))}
            />
          </label>
          <p>
            {m.dictionary ? (
              'Ключи объектов задают имена колонок справочника.'
            ) : (
              <>
                Укажите значения по именам параметров или оставьте <code>{'[{}]'}</code> для
                умолчаний.
              </>
            )}
          </p>
        </>
      )}
      {table && (
        <div className={styles.filters}>
          {!params.length && (
            <p>Добавьте параметры на вкладке «Параметры» для сопоставления колонок.</p>
          )}
          {[...new Set([...params, ...Object.keys(table.columns)])].map((name) => (
            <label key={name}>
              Колонка для {name}
              <input
                value={Object.hasOwn(table.columns, name) ? table.columns[name] : ''}
                onChange={(e) =>
                  update([[material, source, 'columns', name], e.target.value || undefined])
                }
              />
            </label>
          ))}
        </div>
      )}
    </>
  );
}

function CombinationSource({
  dataset,
  update,
}: {
  dataset: NonNullable<NonNullable<Definition['materialization']>['dataset']>;
  update: Update;
}) {
  const { dataset_id: id, version, table } = dataset;
  const catalog = usePublishedDatasets();
  const source = useDatasetSource(id, version);
  const items = catalog.error ? [] : (catalog.data ?? []);
  const tables = source.error ? [] : (source.data?.tables ?? []);
  const path = [material, 'dataset'];
  return (
    <div className={styles.filters}>
      <label>
        Набор данных
        <select
          value={id}
          onChange={(e) => update([path, { dataset_id: e.target.value, table: '', columns: {} }])}
        >
          <option value="" disabled>
            {catalog.isPending
              ? 'Загрузка…'
              : items.length
                ? 'Выберите набор'
                : 'Нет опубликованных наборов'}
          </option>
          {id && !items.some((item) => item.id === id) && <option value={id}>{id}</option>}
          {items.map((item) => (
            <option key={item.id} value={item.id}>
              {item.label}
            </option>
          ))}
        </select>
      </label>
      {catalog.error && <Failure error={catalog.error} retry={() => catalog.refetch()} />}
      <NumberField
        label="Версия (пусто — последняя)"
        value={version}
        onChange={(v) => update([[...path, 'version'], v], [[...path, 'table'], ''])}
      />
      <label>
        Таблица источника
        <select
          value={table}
          disabled={!tables.length}
          onChange={(e) => update([[...path, 'table'], e.target.value])}
        >
          <option value="" disabled>
            {source.isLoading ? 'Загрузка…' : 'Выберите таблицу'}
          </option>
          {table && !tables.includes(table) && (
            <option disabled value={table}>
              {table} · нет в списке
            </option>
          )}
          {tables.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
      </label>
      {source.error && <Failure error={source.error} retry={() => source.refetch()} />}
    </div>
  );
}

function Strategies({ definition, update }: Fields) {
  const configs = definition.materialization!.incremental ?? {};
  const names = new Set([
    ...definition.outputs.map((o) => o.table).filter(Boolean),
    ...Object.keys(configs),
  ]);
  if (!names.size) return <p>Добавьте выходы в редакторе набора.</p>;
  return (
    <>
      {[...names].map((name) => {
        const current = Object.hasOwn(configs, name) ? configs[name] : undefined;
        const path = [material, 'incremental', name];
        const output = definition.outputs.find((o) => o.table === name);
        function strategy(mode: string) {
          if (mode === 'full')
            update([
              Object.keys(configs).length === 1 ? [material, 'incremental'] : path,
              undefined,
            ]);
          else
            update([
              path,
              { mode, cursor: current?.cursor ?? '', key: mode === 'upsert' ? '' : undefined },
            ]);
        }
        return (
          <div key={name} className={styles.filters}>
            <label>
              Таблица {name}
              <select value={current?.mode ?? 'full'} onChange={(e) => strategy(e.target.value)}>
                <option value="full">Полная замена</option>
                <option value="append" disabled={!output}>
                  Append · добавить строки
                </option>
                <option value="upsert" disabled={!output}>
                  Upsert · обновить по ключу
                </option>
              </select>
            </label>
            {current &&
              (['cursor', 'key'] as const).map((field) => {
                if (field === 'key' && current.mode !== 'upsert') return null;
                const columns = (output?.columns ?? [])
                  .filter(
                    (c) => field === 'key' || ['integer', 'date', 'datetime'].includes(c.type),
                  )
                  .map((c) => c.name);
                const value = current[field] ?? '';
                return (
                  <label key={field}>
                    {field === 'key' ? 'Ключ' : 'Колонка позиции'} · {name}
                    <select
                      value={value}
                      onChange={(e) => update([[...path, field], e.target.value])}
                    >
                      <option value="">Выберите колонку</option>
                      {value && !columns.includes(value) && (
                        <option value={value}>{value} · нет в списке</option>
                      )}
                      {columns.map((c, i) => (
                        <option key={i} value={c}>
                          {c}
                        </option>
                      ))}
                    </select>
                  </label>
                );
              })}
          </div>
        );
      })}
      {Object.keys(configs).length > 0 && (
        <p>
          Отберите новые строки в графе по <code>_params.last_value</code>. Сначала позиция равна
          NULL, затем хранит максимум колонки типа integer, date или datetime.
        </p>
      )}
    </>
  );
}
