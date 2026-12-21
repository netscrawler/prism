import { Combobox, useCombobox } from '@mantine/core';
import { X } from 'lucide-react';
import styles from './NameFilter.module.css';

type Props = {
  label: string;
  id: string;
  available: { id: string; name: string }[] | undefined;
  loading: boolean;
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
  onOpen,
  selected,
  search,
  onSearch,
  onChange,
}: Props) {
  const box = useCombobox({
    onDropdownOpen: onOpen,
    onDropdownClose: () => box.resetSelectedOption(),
  });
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
                box.resetSelectedOption();
                box.openDropdown();
              }}
            />
          </Combobox.Target>
        </label>
        <Combobox.Dropdown className={styles.commands}>
          <Combobox.Options aria-label={'Варианты · ' + label.toLowerCase()}>
            {options?.map(({ id, name }) => (
              <Combobox.Option key={id} value={id}>
                {name}
              </Combobox.Option>
            ))}
          </Combobox.Options>
          {!options?.length && (
            <Combobox.Empty role="status">
              {loading ? 'Загрузка…' : 'Нет совпадений.'}
            </Combobox.Empty>
          )}
        </Combobox.Dropdown>
      </Combobox>
      {selected.length > 0 && (
        <div className={styles.selected}>
          {selected.map((id) => {
            const name =
              available?.find((item) => item.id === id)?.name ??
              (loading ? 'Загрузка…' : 'Недоступно');
            return (
              <button
                key={id}
                type="button"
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
