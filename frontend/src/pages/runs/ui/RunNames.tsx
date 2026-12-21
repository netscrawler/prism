import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { getRunFilterOptions, readError, type RunFilterOption } from '../../../shared/api';
import { NameFilter } from '../../../shared/ui/NameFilter';
import { RequestId } from '../../../shared/ui/RequestId';
import { useSessionState } from '../../../entities/session';

function distinctNames(items: RunFilterOption[]) {
  if (!Array.isArray(items)) throw new Error('Не удалось прочитать варианты фильтра.');
  const counts = new Map<string, number>();
  const suffixCounts = new Map<string, number>();
  for (const item of items) {
    if (
      typeof item?.id !== 'string' ||
      !item.id ||
      typeof item.name !== 'string' ||
      !item.name.trim()
    )
      throw new Error('Не удалось прочитать варианты фильтра.');
    counts.set(item.name, (counts.get(item.name) ?? 0) + 1);
    const suffix = item.id.slice(-6);
    suffixCounts.set(suffix, (suffixCounts.get(suffix) ?? 0) + 1);
  }
  return items.map((item) => {
    if (counts.get(item.name) === 1) return item;
    const suffix = item.id.slice(-6);
    const tag = suffixCounts.get(suffix) === 1 ? suffix : item.id;
    return { id: item.id, name: item.name + ' · ' + tag };
  });
}

async function readOptions({ signal }: { signal: AbortSignal }) {
  const result = await getRunFilterOptions({ signal, cache: 'no-store' });
  if (!result.data) throw readError(result);
  return { reports: distinctNames(result.data.reports), actors: distinctNames(result.data.actors) };
}

type Selection = { reports: string[]; actors: string[] };

export function RunNames({
  full,
  reports,
  actors,
  onChange,
}: Selection & { full: boolean; onChange: (selection: Selection) => void }) {
  const { version } = useSessionState();
  const [reportSearch, setReportSearch] = useState('');
  const [actorSearch, setActorSearch] = useState('');
  const options = useQuery({
    queryKey: ['run-filter-options', version],
    queryFn: readOptions,
    enabled: reports.length > 0 || actors.length > 0,
    staleTime: Infinity,
    retry: false,
    gcTime: 0,
  });
  const available = options.error || options.isFetching ? undefined : options.data;
  const shared = { loading: options.isFetching, onOpen: () => void options.refetch() };
  const error = options.error;
  return (
    <>
      <NameFilter
        {...shared}
        label="Отчёты"
        id="runs-reports"
        available={available?.reports}
        selected={reports}
        search={reportSearch}
        onSearch={setReportSearch}
        onChange={(ids) => {
          setReportSearch('');
          onChange({ reports: ids, actors });
        }}
      />
      {full && (
        <NameFilter
          {...shared}
          label="Авторы"
          id="runs-actors"
          available={available?.actors}
          selected={actors}
          search={actorSearch}
          onSearch={setActorSearch}
          onChange={(ids) => {
            setActorSearch('');
            onChange({ reports, actors: ids });
          }}
        />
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
    </>
  );
}
