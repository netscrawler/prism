import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import {
  AppliedFilters,
  FilterOptionsError,
  sameSelection,
  selectedNames,
} from '../../../shared/ui/AppliedFilters';
import appliedStyles from '../../../shared/ui/AppliedFilters.module.css';
import { CreatedPeriod, emptyPeriod, periodSummary } from '../../../shared/ui/CreatedPeriod';
import { NameFilter } from '../../../shared/ui/NameFilter';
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
export const initialFilters = { selected: empty, from: '', to: '' };
export const initialDraft = { selected: empty, search: blank, period: emptyPeriod };
type Props = {
  draft: typeof initialDraft;
  change: (draft: typeof initialDraft) => void;
  hidden: boolean;
  applied: typeof initialFilters | undefined;
  apply: (next: typeof initialFilters) => void;
};

export function Filters({ hidden, applied, apply, draft, change }: Props) {
  const { version } = useSessionState();
  const { selected, search, period } = draft;
  const { from, to } = period;
  const invalid = !!from && !!to && Date.parse(from + 'Z') >= Date.parse(to + 'Z');
  const options = useQuery({
    queryKey: ['audit-filter-options', version],
    queryFn: readOptions,
    enabled: fields.some(([key]) => selected[key].length || applied?.selected[key].length),
    staleTime: Infinity,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  });
  const { error, isFetching } = options;

  const conditions = applied
    ? fields.flatMap(([key, label]) =>
        selectedNames(label, applied.selected[key], options.data?.[key]),
      )
    : [];
  if (applied && (applied.from || applied.to))
    conditions.push(periodSummary(applied.from, applied.to, 'UTC'));
  const dirty =
    applied &&
    (applied.from !== from ||
      applied.to !== to ||
      fields.some(([key]) => !sameSelection(applied.selected[key], selected[key])));

  return (
    <>
      <form
        hidden={hidden}
        className={styles.filters + ' ' + css.filters}
        autoComplete="off"
        onReset={() => {
          change(initialDraft);
          apply(initialFilters);
        }}
        onSubmit={(event) => {
          event.preventDefault();
          if (invalid) {
            document.getElementById('audit-period-target')?.focus();
            return;
          }
          apply({ selected, from, to });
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
            onSearch={(text) => change({ ...draft, search: { ...search, [key]: text } })}
            onChange={(ids) => {
              change({
                ...draft,
                search: { ...search, [key]: '' },
                selected: { ...selected, [key]: ids },
              });
            }}
          />
        ))}
        <CreatedPeriod
          id="audit-period"
          label="Период, UTC"
          zone="UTC"
          seconds
          {...period}
          error={invalid ? 'Конец интервала должен быть позже начала.' : undefined}
          onChange={(period) => change({ ...draft, period })}
        />
        <div className={appliedStyles.actions}>
          <button type="submit" className={styles.create}>
            Применить
          </button>
          <button type="reset">Сбросить</button>
        </div>
      </form>
      <FilterOptionsError error={error} refetch={options.refetch} />
      {applied && <AppliedFilters conditions={conditions} dirty={!!dirty} />}
    </>
  );
}
