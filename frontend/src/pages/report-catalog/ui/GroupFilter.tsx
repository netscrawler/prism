import { Combobox, useCombobox } from '@mantine/core';
import { useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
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
  const box = useCombobox({ onDropdownClose: () => box.resetSelectedOption() });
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
    enabled: full && (box.dropdownOpened || selected.length > 0),
    retry: false,
    gcTime: 0,
  });
  const available = full ? (groups.error ? [] : groups.data) : me.group_details;
  const needle = search.trim().toLowerCase();
  const options = available?.filter(
    ({ id, name }) => !selected.includes(id) && name.toLowerCase().includes(needle),
  );

  return (
    <>
      <Combobox
        store={box}
        middlewares={{ size: true }}
        onOptionSubmit={(id) => {
          onChange([...selected, id]);
          box.closeDropdown();
        }}
      >
        <label>
          Группы
          <Combobox.Target withExpandedAttribute>
            <input
              id="report-group"
              role="combobox"
              aria-autocomplete="list"
              placeholder="Поиск по названию"
              value={search}
              onFocus={() => box.openDropdown()}
              onClick={() => box.openDropdown()}
              onBlur={() => box.closeDropdown()}
              onChange={(event) => {
                onSearch(event.target.value);
                box.resetSelectedOption();
                box.openDropdown();
              }}
            />
          </Combobox.Target>
        </label>
        <Combobox.Dropdown className={styles.commands}>
          <Combobox.Options aria-label="Доступные группы">
            {options?.map(({ id, name }) => (
              <Combobox.Option key={id} value={id}>
                {name}
              </Combobox.Option>
            ))}
          </Combobox.Options>
          {!options?.length && (
            <Combobox.Empty role="status">
              {groups.isLoading
                ? 'Загружаем группы…'
                : groups.error
                  ? 'Не удалось загрузить группы.'
                  : 'Нет подходящих групп.'}
            </Combobox.Empty>
          )}
        </Combobox.Dropdown>
      </Combobox>
      {groups.error && (
        <div className={styles.selectedGroups} role="alert">
          {groups.error.message}
          {'requestId' in groups.error && typeof groups.error.requestId === 'string' && (
            <RequestId requestId={groups.error.requestId} />
          )}
          <button onClick={() => void groups.refetch()}>Повторить загрузку групп</button>
        </div>
      )}
      {selected.length > 0 && (
        <div className={styles.selectedGroups}>
          {selected.map((id) => {
            const name =
              available?.find((group) => group.id === id)?.name ??
              (groups.isLoading ? 'Загрузка…' : 'Недоступная группа');
            return (
              <button
                key={id}
                aria-label={'Убрать ' + name}
                onClick={() => {
                  onChange(selected.filter((value) => value !== id));
                  box.focusTarget();
                }}
              >
                {name} <X size={13} aria-hidden />
              </button>
            );
          })}
        </div>
      )}
    </>
  );
}
