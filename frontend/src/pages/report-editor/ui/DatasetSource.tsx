import { useDatasetSource, usePublishedDatasets } from '../../../features/dataset-source';
import type { ReportValues } from '../model/components';
import { parameterTypes, validateParameter } from '../../../features/report-parameters';
import type { DatasetSource as Source } from '../../../shared/api';
import styles from './NodeForm.module.css';

type Props = {
  properties: Record<string, unknown>;
  parameters: ReportValues['parameters'];
  change: (changes: Record<string, unknown>) => void;
  constant: (name: string) => string | undefined;
  bind: (name: string, mode?: 'constants' | 'references', value?: string) => void;
};

export function DatasetSource({ properties, parameters, change, constant, bind }: Props) {
  const {
    dataset_id: id = '',
    version,
    table = '',
    references = {},
    constants = {},
  } = properties as {
    dataset_id?: string;
    version?: number;
    table?: string;
    references?: Record<string, string>;
    constants?: Record<string, unknown>;
  };
  const catalog = usePublishedDatasets();
  const source = useDatasetSource(id, version);
  const data = source.isError ? undefined : source.data;
  const items = catalog.isError ? [] : (catalog.data ?? []);
  const obsolete = data
    ? [...new Set([...Object.keys(constants), ...Object.keys(references)])].filter(
        (name) => !data.parameters.some((p) => p.name === name),
      )
    : [];
  return (
    <>
      <label>
        Набор данных
        <select
          name="/properties/dataset_id"
          value={id}
          onChange={(e) =>
            change({
              dataset_id: e.target.value,
              version: undefined,
              table: undefined,
              references: undefined,
              constants: undefined,
            })
          }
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
      {catalog.isError && (
        <p role="alert">
          Не удалось загрузить наборы.{' '}
          <button type="button" onClick={() => void catalog.refetch()}>
            Повторить
          </button>
        </p>
      )}
      {id && (
        <>
          <label>
            Версия набора
            <select
              value={version === undefined ? 'latest' : 'fixed'}
              onChange={(e) =>
                change({ version: e.target.value === 'fixed' ? data?.version : undefined })
              }
            >
              <option value="latest">
                Последняя{version === undefined && data && ' · ' + data.version}
              </option>
              <option value="fixed" disabled={!data && version === undefined}>
                Закреплённая
              </option>
            </select>
          </label>
          {version !== undefined && (
            <label>
              Номер публикации
              <input
                name="/properties/version"
                inputMode="numeric"
                maxLength={10}
                value={version || ''}
                onChange={(e) => {
                  if (/^\d*$/.test(e.target.value)) change({ version: Number(e.target.value) });
                }}
              />
            </label>
          )}
          {version === 0 && (
            <span className={styles.error}>Укажите положительный номер версии.</span>
          )}
          {source.isLoading && <p role="status">Загрузка публикации…</p>}
          {source.isError && (
            <p role="alert">
              Не удалось загрузить публикацию.{' '}
              <button type="button" onClick={() => void source.refetch()}>
                Повторить
              </button>
            </p>
          )}
          {data && (
            <>
              <label>
                Таблица набора
                <select
                  name="/properties/table"
                  value={table}
                  onChange={(e) => change({ table: e.target.value })}
                >
                  <option value="" disabled>
                    Выберите таблицу
                  </option>
                  {table && !data.tables.includes(table) && (
                    <option disabled value={table}>
                      {table} · недоступна
                    </option>
                  )}
                  {data.tables.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
              </label>
              {!!data.parameters.length && <h3>Параметры набора</h3>}
              {data.parameters.map((p) => (
                <Binding
                  key={p.name}
                  p={p}
                  parameters={parameters}
                  bind={bind}
                  val={constant(p.name)}
                  reference={Object.hasOwn(references, p.name) ? references[p.name] : undefined}
                />
              ))}
              {obsolete.map((name) => (
                <button key={name} type="button" onClick={() => bind(name)}>
                  Убрать отсутствующий параметр {name}
                </button>
              ))}
            </>
          )}
        </>
      )}
    </>
  );
}

function Binding({
  p,
  parameters,
  bind,
  val,
  reference: ref,
}: Pick<Props, 'parameters' | 'bind'> & {
  p: Source['parameters'][number];
  val?: string;
  reference?: string;
}) {
  const { name, type } = p;

  const options = parameters?.filter((item) => item.name && item.type === type) ?? [];
  const required = p.required && !p.has_default;
  const field = { ...p, has_options: false, required };
  const error = ref === undefined && validateParameter(field, val);
  function set(value: string) {
    const raw = ['number', 'integer', 'boolean'].includes(type) && !validateParameter(field, value);
    bind(name, 'constants', raw ? value : JSON.stringify(value));
  }
  return (
    <div className={styles.binding}>
      <label>
        {name} · {parameterTypes[type]}
        <select
          aria-label={'Привязка ' + name}
          value={val !== undefined ? 'constant' : ref ? 'ref:' + ref : ''}
          onChange={(e) => {
            const option = e.target.value;
            if (option === 'constant') set(type === 'boolean' ? 'false' : '');
            else if (option) bind(name, 'references', JSON.stringify(option.slice(4)));
            else bind(name);
          }}
        >
          <option value="">
            {p.has_default ? 'По умолчанию' : required ? 'Выберите значение' : 'Не передавать'}
          </option>
          <option value="constant">Константа</option>
          {ref && !options.some((o) => o.name === ref) && (
            <option value={'ref:' + ref} disabled>
              {ref} · недоступен
            </option>
          )}
          {options.map((o) => (
            <option key={o.name} value={'ref:' + o.name}>
              Параметр · {o.name}
            </option>
          ))}
        </select>
      </label>
      {val !== undefined && (
        <label>
          Константа {name}
          {type === 'boolean' ? (
            <select value={val} onChange={(e) => set(e.target.value)}>
              <option value="true">Да</option>
              <option value="false">Нет</option>
            </select>
          ) : (
            <input
              value={val}
              type={type === 'date' ? 'date' : 'text'}
              onChange={(e) => set(e.target.value)}
            />
          )}
        </label>
      )}
      {error && <span className={styles.error}>{error}</span>}
    </div>
  );
}
