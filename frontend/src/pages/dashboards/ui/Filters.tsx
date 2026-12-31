import {
  useOptions,
  changeFilter,
  validFilters,
  type Values,
  FilterFields,
} from '../../../features/dashboard-filters';
import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import type { DashboardFilterField } from '../../../shared/api';
import { Failure } from '../../../shared/ui/Failure';
import { compactSummary, filterSummary, sameFilters } from '../model/filters';
import css from './Viewer.module.css';

function readSets(key: string) {
  const sets: unknown = JSON.parse(localStorage.getItem(key) ?? '{}');
  if (!sets || typeof sets !== 'object' || Array.isArray(sets)) throw new Error();
  return new Map<string, unknown>(Object.entries(sets));
}

export function useFilterDraft(
  id: string,
  version: number,
  fields: DashboardFilterField[],
  applied: Values,
  apply: (values: Values) => void,
  restart: (error?: Error) => void,
  saved?: Values,
) {
  const [previous, setPrevious] = useState(applied);
  const [draft, setDraft] = useState(saved ?? applied);
  const [invalid, setInvalid] = useState(false);
  function change(values: Values) {
    setDraft(values);
    setInvalid(false);
  }
  function restore() {
    change(applied);
  }
  if (previous !== applied) {
    setPrevious(applied);
    restore();
  }
  const { data, error, refetch, isFetching, isPlaceholderData, input, delayed, ready, choices } =
    useOptions(id, version, fields, draft, restart);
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
  const dirty = !sameFilters(draft, applied);
  const valid = validFilters(fields, draft);
  const canApply = dirty && valid && !loading && !stale;
  const warnings = isPlaceholderData || data?.version !== version ? {} : data.option_warnings;
  function submit() {
    if (!valid) setInvalid(true);
    else if (canApply) apply(draft);
  }
  return {
    draft,
    dirty,
    changes: dirty ? { draft, restore, apply: canApply ? submit : undefined } : undefined,
    change,
    invalid,
    submit,
    blocked: loading || stale,
    unavailable: !loading && ready && !error && stale,
    input: { fields, values: draft, options, warnings, loading },
    error,
    refetch,
  };
}

export function Filters({
  phone,
  id,
  form,
  panelName,
  applied,
  entry,
  apply,
}: {
  phone: boolean;
  id: string;
  panelName: (id: string) => string;
  form: ReturnType<typeof useFilterDraft>;
  applied: Values;
  entry: readonly unknown[];
  apply: (values: Values) => void;
}) {
  const { state } = useSessionState();
  const key =
    state.status === 'authenticated' && id ? 'dashboard-filters:' + state.me.id + ':' + id : '';
  const client = useQueryClient();
  const snapshot = [...entry, 'filters'];
  const [saved] = useState(() =>
    client.getQueryData<{ name: string; open: boolean; expanded: boolean }>(snapshot),
  );
  const [name, setName] = useState(saved?.name ?? '');
  const [open, setOpen] = useState(saved?.open ?? false);
  const [expanded, setExpanded] = useState(saved?.expanded ?? false);
  useBeforeSessionCheck(() => client.setQueryData(snapshot, { name, open, expanded }));
  const [sets, setSets] = useState(() => {
    try {
      return key ? readSets(key) : null;
    } catch {
      return null;
    }
  });
  const [message, setMessage] = useState('');
  const { dirty, change, blocked } = form;
  const { fields } = form.input;
  const inline =
    !phone &&
    (fields.length === 1 ||
      (fields.length === 2 && fields.some((field) => field.type === 'period')));
  const collapsed = !inline && !expanded;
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
    <div className={css.filters} data-inline={inline || undefined}>
      {!inline && (
        <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          Фильтры · {compactSummary(applied)}
        </button>
      )}
      {collapsed && dirty && <span role="status">Изменения не применены</span>}
      {collapsed &&
        (form.unavailable || form.invalid || Object.keys(form.input.warnings).length > 0) && (
          <span role="alert">Проверьте фильтры</span>
        )}
      <form
        hidden={collapsed}
        onSubmit={(event) => {
          event.preventDefault();
          form.submit();
        }}
      >
        <FilterFields
          {...form.input}
          panelName={panelName}
          onChange={(id, value) => change(changeFilter(fields, form.draft, id, value))}
        />

        {form.invalid && <p role="alert">Проверьте значения и границы фильтров.</p>}
        {form.unavailable && (
          <p role="alert">Вариант больше недоступен. Измените выбор или сбросьте фильтры.</p>
        )}
        <div className={css.controls}>
          {dirty && (
            <button className={css.save} disabled={blocked}>
              Применить изменения
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              change({});
              apply({});
            }}
          >
            Сбросить фильтры
          </button>
          {dirty && !collapsed && (
            <span role="status">Изменения не применены. На панелях · {filterSummary(applied)}</span>
          )}
        </div>
      </form>
      {form.error && <Failure error={form.error} retry={() => form.refetch()} />}
      {key && (
        <details
          hidden={collapsed}
          open={open}
          onToggle={(event) => setOpen(event.currentTarget.open)}
        >
          <summary title="Личные наборы в этом браузере">Личные наборы</summary>
          <span>Хранятся только в этом браузере.</span>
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
                        change(values);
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
              <button disabled={!name.trim() || blocked || dirty} onClick={save}>
                Сохранить применённые фильтры
              </button>
              {message && <span role="status">{message}</span>}
            </div>
          ) : (
            <p role="alert">Хранилище наборов недоступно.</p>
          )}
        </details>
      )}
    </div>
  );
}
