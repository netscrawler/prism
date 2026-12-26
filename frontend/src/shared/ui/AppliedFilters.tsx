import styles from './AppliedFilters.module.css';

export function sameSelection(a: string[], b: string[]) {
  return a.length === b.length && a.every((id) => b.includes(id));
}

export function selectedNames(
  label: string,
  ids: string[],
  options: { id: string; name: string }[] | undefined,
) {
  return ids.map(
    (id) => label + ': ' + (options?.find((item) => item.id === id)?.name ?? 'Недоступно'),
  );
}

export function AppliedFilters({ conditions, dirty }: { conditions: string[]; dirty: boolean }) {
  return (
    <div className={styles.summary} role="status" aria-label="Применённые фильтры">
      {dirty && <strong>Есть неприменённые изменения</strong>}
      <span>
        {conditions.length
          ? 'Применено (' + conditions.length + '): ' + conditions.join(' · ')
          : 'Без фильтров'}
      </span>
    </div>
  );
}

export function FilterOptionsError({
  error,
  refetch,
}: {
  error: Error | null;
  refetch: () => Promise<unknown>;
}) {
  if (!error) return null;
  return (
    <div role="alert">
      {error.message}
      <button type="button" onClick={() => void refetch()}>
        Повторить загрузку фильтров
      </button>
    </div>
  );
}
