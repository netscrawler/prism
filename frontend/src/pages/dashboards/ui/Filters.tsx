import { useDebouncedValue } from '@mantine/hooks';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useBeforeSessionCheck, useSession, useSessionState } from '../../../entities/session';
import {
  isTemporaryReadError,
  readError,
  viewDashboard,
  type DashboardFilterField,
} from '../../../shared/api';
import { Failure } from '../../../shared/ui/Failure';
import { changeFilter, validFilters, type Values } from '../model/filters';
import { FilterFields } from './FilterFields';
import css from './Viewer.module.css';

function readSets(key: string) {
  const sets: unknown = JSON.parse(localStorage.getItem(key) ?? '{}');
  if (!sets || typeof sets !== 'object' || Array.isArray(sets)) throw new Error();
  return new Map<string, unknown>(Object.entries(sets));
}

export function Filters({
  id,
  fields,
  version,
  applied,
  entry,
  apply,
  restart,
}: {
  id: string;
  fields: DashboardFilterField[];
  version: number;
  applied: Values;
  entry: readonly unknown[];
  apply: (values: Values) => void;
  restart: (error?: Error) => void;
}) {
  const key = 'dashboard-filters:' + useSession().id + ':' + id;
  const session = useSessionState();
  const client = useQueryClient();
  const snapshot = [...entry, 'filters'];
  const [saved] = useState(() =>
    client.getQueryData<{ draft: Values; name: string; open: boolean }>(snapshot),
  );
  const [draft, setDraft] = useState(saved?.draft ?? applied);
  const [invalid, setInvalid] = useState(false);
  const [name, setName] = useState(saved?.name ?? '');
  const [open, setOpen] = useState(saved?.open ?? false);
  useBeforeSessionCheck(() => client.setQueryData(snapshot, { draft, name, open }));
  const [sets, setSets] = useState(() => {
    try {
      return readSets(key);
    } catch {
      return null;
    }
  });
  const [message, setMessage] = useState('');
  const parents = new Set(fields.flatMap((field) => field.depends_on ?? []));
  const dependencies = Object.fromEntries(Object.entries(draft).filter(([id]) => parents.has(id)));
  const input = JSON.stringify(dependencies);
  const [delayed] = useDebouncedValue(input, 250);
  const choices = fields.filter((f) => f.type === 'single' || f.type === 'multi');
  const ready = input === delayed && validFilters(fields, dependencies);
  const { data, error, refetch, isFetching, isPlaceholderData } = useQuery({
    queryKey: ['dashboard-options', session.version, id, version, input],
    enabled: !!choices.length && ready,
    placeholderData: keepPreviousData,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => {
      const response = await viewDashboard({
        path: { id },
        body: { panels: [], options_only: true, values: dependencies },
        signal,
      });
      if (!response.data) throw readError(response);
      return response.data;
    },
  });
  useEffect(() => {
    if (data && data.version !== version) restart();
    if (error && !isTemporaryReadError(error) && 'status' in error && error.status !== 422)
      restart(error.status === 409 ? undefined : error);
  }, [data, error, restart, version]);
  const loading = isFetching || input !== delayed;
  const options = data?.version === version ? { ...data.options } : {};
  if (isPlaceholderData || !ready) {
    for (const field of choices) if (field.depends_on?.length) delete options[field.id];
  }
  const stale = choices.some(({ id }) => {
    if (!Object.hasOwn(draft, id)) return false;
    const value = draft[id];
    const list = Object.hasOwn(options, id) ? options[id] : undefined;
    return !(Array.isArray(value) ? value : [value]).every((item) => list?.includes(item));
  });
  function save() {
    try {
      const current = readSets(key);
      if (current.has(name.trim())) {
        setMessage('Набор с таким именем уже есть.');
        return;
      }
      current.set(name.trim(), applied);
      localStorage.setItem(key, JSON.stringify(Object.fromEntries(current)));
      setSets(current);
      setName('');
      setMessage('Набор сохранён.');
    } catch {
      setMessage('Не удалось сохранить набор в браузере.');
    }
  }
  return (
    <div className={css.filters}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (!validFilters(fields, draft)) setInvalid(true);
          else if (!loading && !stale) apply(draft);
        }}
      >
        <FilterFields
          fields={fields}
          values={draft}
          options={options}
          warnings={isPlaceholderData || data?.version !== version ? {} : data.option_warnings}
          loading={loading}
          onChange={(id, value) => {
            setDraft(changeFilter(fields, draft, id, value));
            setInvalid(false);
          }}
        />

        {invalid && <p role="alert">Проверьте значения и границы фильтров.</p>}
        {!loading && ready && !error && stale && (
          <p role="alert">Вариант больше недоступен. Измените выбор или сбросьте фильтры.</p>
        )}
        <div className={css.controls}>
          <button disabled={loading || stale}>Применить</button>
          <button
            type="button"
            onClick={() => {
              setDraft({});
              setInvalid(false);
              apply({});
            }}
          >
            Сбросить фильтры
          </button>
        </div>
      </form>
      {error && <Failure error={error} retry={() => refetch()} />}
      <details open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
        <summary>Личные наборы в этом браузере</summary>
        {sets ? (
          <div className={css.controls}>
            {sets.size > 0 && (
              <label>
                Набор{' '}
                <select
                  aria-label="Набор"
                  value=""
                  onChange={(event) => {
                    const values = sets.get(event.target.value);
                    if (validFilters(fields, values)) {
                      setDraft(values);
                      setInvalid(false);
                      apply(values);
                      setMessage('');
                    } else setMessage('Набор не подходит для этой публикации.');
                  }}
                >
                  <option value="" disabled>
                    Выберите набор
                  </option>
                  {[...sets.keys()].map((label) => (
                    <option value={label} key={label}>
                      {label}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <label>
              Название <input value={name} onChange={(event) => setName(event.target.value)} />
            </label>
            <button
              disabled={
                !name.trim() ||
                stale ||
                loading ||
                JSON.stringify(draft) !== JSON.stringify(applied)
              }
              onClick={save}
            >
              Сохранить применённые фильтры
            </button>
            {message && <span role="status">{message}</span>}
          </div>
        ) : (
          <p role="alert">Хранилище наборов недоступно.</p>
        )}
      </details>
    </div>
  );
}
