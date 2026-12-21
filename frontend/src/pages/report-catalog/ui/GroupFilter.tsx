import { useQuery } from '@tanstack/react-query';
import { NameFilter } from '../../../shared/ui/NameFilter';
import { can, useSession, useSessionState } from '../../../entities/session';
import { listGroups, readError, type GroupListItem } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from './Catalog.module.css';

type Props = {
  selected: string[];
  search: string;
  onSearch: (text: string) => void;
  onChange: (ids: string[]) => void;
};

export function GroupFilter({ selected, search, onSearch, onChange }: Props) {
  const me = useSession();
  const { version } = useSessionState();
  const full = can(me, 'edit_reports');
  const groups = useQuery({
    queryKey: ['catalog-groups', version],
    queryFn: async ({ signal }) => {
      const result = await listGroups({ signal });
      if (!result.data) throw readError(result);
      const items: GroupListItem[] = result.data.items;
      if (
        !Array.isArray(items) ||
        !items.every(
          (item) =>
            typeof item?.id === 'string' && item.id && typeof item.name === 'string' && item.name,
        )
      )
        throw new Error('Не удалось прочитать список групп.');
      return items;
    },
    enabled: full && selected.length > 0,
    staleTime: Infinity,
    retry: false,
    gcTime: 0,
  });
  const available = full
    ? groups.error || groups.isFetching
      ? []
      : groups.data
    : me.group_details;
  return (
    <>
      <NameFilter
        id="report-group"
        label="Группы"
        available={available}
        loading={groups.isFetching}
        onOpen={() => {
          if (full) void groups.refetch();
        }}
        selected={selected}
        search={search}
        onSearch={onSearch}
        onChange={onChange}
      />
      {groups.error && (
        <div className={styles.selectedGroups} role="alert">
          {groups.error.message}
          {'requestId' in groups.error && typeof groups.error.requestId === 'string' && (
            <RequestId requestId={groups.error.requestId} />
          )}
          <button onClick={() => void groups.refetch()}>Повторить загрузку групп</button>
        </div>
      )}
    </>
  );
}
