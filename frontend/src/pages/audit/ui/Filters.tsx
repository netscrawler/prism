import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useSessionState } from '../../../entities/session';
import type { ListAuditEventsData } from '../../../shared/api';
import { CreatedPeriod } from '../../../shared/ui/CreatedPeriod';
import { NameFilter } from '../../../shared/ui/NameFilter';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { readOptions } from '../model/options';
import css from './Audit.module.css';

const fields = [
  ['actors', 'Исполнители'],
  ['actions', 'Действия'],
  ['object_types', 'Типы объектов'],
  ['objects', 'Объекты'],
] as const;
type Field = (typeof fields)[number][0];
const empty: Record<Field, string[]> = { actors: [], actions: [], object_types: [], objects: [] };
const blank = { actors: '', actions: '', object_types: '', objects: '' };
type Props = {
  hidden: boolean;
  loading: boolean;
  apply: (next: NonNullable<ListAuditEventsData['query']>) => void;
};

function values(ids: string[]) {
  return ids.length ? ids : undefined;
}

export function Filters({ hidden, loading, apply }: Props) {
  const { version } = useSessionState();
  const [selected, setSelected] = useState(empty);
  const [search, setSearch] = useState(blank);
  const [period, setPeriod] = useState({ from: '', to: '' });
  const from = period.from ? new Date(period.from + 'Z').toISOString() : undefined;
  const to = period.to ? new Date(period.to + 'Z').toISOString() : undefined;
  const invalid = !!from && !!to && from >= to;
  const options = useQuery({
    queryKey: ['audit-filter-options', version],
    queryFn: readOptions,
    enabled: fields.some(([key]) => selected[key].length > 0),
    staleTime: Infinity,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  });
  const { error, isFetching } = options;

  return (
    <form
      hidden={hidden}
      className={styles.filters + ' ' + css.filters}
      autoComplete="off"
      onReset={() => {
        setSelected(empty);
        setSearch(blank);
        setPeriod({ from: '', to: '' });
        apply({});
      }}
      onSubmit={(event) => {
        event.preventDefault();
        if (invalid) {
          document.getElementById('audit-period-target')?.focus();
          return;
        }
        apply({
          actor_id: values(selected.actors.filter((id) => !id.startsWith('['))),
          actor_ref: values(selected.actors.filter((id) => id.startsWith('['))),
          action: values(selected.actions),
          object_type: values(selected.object_types),
          object_ref: values(selected.objects),
          from,
          to,
        });
      }}
    >
      {fields.map(([key, label]) => (
        <NameFilter
          key={key}
          id={'audit-' + key}
          label={label}
          loading={isFetching}
          onOpen={() => void options.refetch()}
          available={error || isFetching ? undefined : options.data?.[key]}
          selected={selected[key]}
          search={search[key]}
          onSearch={(text) => setSearch({ ...search, [key]: text })}
          onChange={(ids) => {
            setSearch({ ...search, [key]: '' });
            setSelected({ ...selected, [key]: ids });
          }}
        />
      ))}
      <CreatedPeriod
        id="audit-period"
        label="Период, UTC"
        zone="UTC"
        seconds
        {...period}
        invalid={invalid}
        onChange={(from, to) => setPeriod({ from, to })}
      />
      <div className={styles.row}>
        <button type="submit" className={styles.create} disabled={loading}>
          Применить
        </button>
        <button type="reset">Сбросить</button>
      </div>
      {invalid && (
        <p role="alert" id="audit-period-error">
          Конец интервала должен быть позже начала.
        </p>
      )}
      {error && (
        <div role="alert">
          {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
          <button type="button" onClick={() => void options.refetch()}>
            Повторить загрузку фильтров
          </button>
        </div>
      )}
    </form>
  );
}
