import { Combobox, useCombobox } from '@mantine/core';
import { X } from 'lucide-react';
import { useState } from 'react';
import styles from './NameFilter.module.css';

const batch = 100;

type Props = {
  label: string;
  id: string;
  available: { id: string; name: string }[] | undefined;
  loading: boolean;
  collapsed?: boolean;
  onOpen: () => void;
  selected: string[];
  search: string;
  onSearch: (text: string) => void;
  onChange: (ids: string[]) => void;
};

export function NameFilter({
  label,
  id,
  available,
  loading,
  collapsed,
  onOpen,
  selected,
  search,
  onSearch,
  onChange,
}: Props) {
  const [limit, setLimit] = useState(batch);
  const box = useCombobox({
    onDropdownOpen: onOpen,
    onDropdownClose: () => {
      setLimit(batch);
      box.resetSelectedOption();
    },
  });
  const choices = selected.length > 0 && (
    <div className={styles.selected} data-collapsed={collapsed || undefined}>
      {selected.map((id) => {
        const name =
          available?.find((item) => item.id === id)?.name ?? (loading ? 'Загрузка…' : 'Недоступно');
        return (
          <button
            key={id}
            type="button"
            aria-label={'Убрать ' + name}
            onClick={() => {
              onChange(selected.filter((value) => value !== id));
              if (!collapsed) box.focusTarget();
            }}
          >
            {name} <X size={13} aria-hidden />
          </button>
        );
      })}
    </div>
  );
  if (collapsed) return choices;

  const needle = search.trim().toLowerCase();
  const options = box.dropdownOpened
    ? available?.filter(
        ({ id, name }) => !selected.includes(id) && name.toLowerCase().includes(needle),
      )
    : undefined;

  return (
    <>
      <Combobox
        store={box}
        keepMounted={false}
        middlewares={{ size: true }}
        onOptionSubmit={(id) => {
          if (!id) {
            setLimit(limit + batch);
            return;
          }
          onChange([...selected, id]);
          box.closeDropdown();
        }}
      >
        <label>
          {label}
          <Combobox.Target withExpandedAttribute>
            <input
              id={id}
              role="combobox"
              aria-autocomplete="list"
              placeholder="Поиск по имени"
              value={search}
              onFocus={() => box.openDropdown()}
              onClick={() => box.openDropdown()}
              onBlur={() => box.closeDropdown()}
              onChange={(event) => {
                onSearch(event.target.value);
                setLimit(batch);
                box.resetSelectedOption();
                box.openDropdown();
              }}
            />
          </Combobox.Target>
        </label>
        <Combobox.Dropdown className={styles.commands}>
          <Combobox.Options aria-label={'Варианты · ' + label.toLowerCase()}>
            {options?.slice(0, limit).map(({ id, name }) => (
              <Combobox.Option key={id} value={id}>
                {name}
              </Combobox.Option>
            ))}
            {options && options.length > limit && (
              <Combobox.Option value="">Показать ещё</Combobox.Option>
            )}
          </Combobox.Options>
          {!options?.length && (
            <Combobox.Empty role="status">
              {loading ? 'Загрузка…' : 'Нет совпадений.'}
            </Combobox.Empty>
          )}
        </Combobox.Dropdown>
      </Combobox>
      {choices}
    </>
  );
}
