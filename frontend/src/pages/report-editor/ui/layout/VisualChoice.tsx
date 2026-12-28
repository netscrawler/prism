import { Combobox, useCombobox } from '@mantine/core';
import { ChevronDown } from 'lucide-react';
import { useId, useState, type ReactNode } from 'react';
import menu from '../../../../shared/ui/NameFilter.module.css';
import styles from './Layout.module.css';

type Choice = { value: string; label: string; sample?: ReactNode };

export function VisualChoice({
  label,
  name,
  value,
  options,
  placeholder,
  onChange,
  field,
  hint,
}: {
  label: string;
  name: string;
  value: string;
  options: Choice[];
  placeholder?: string;
  onChange: (value: string) => void;
  field?: string;
  hint?: string;
}) {
  const selectedId = useId();
  const [navigating, setNavigating] = useState(false);
  const box = useCombobox({
    onDropdownClose: () => {
      box.resetSelectedOption();
      setNavigating(false);
    },
    onDropdownOpen: () => box.updateSelectedOptionIndex('selected', { scrollIntoView: true }),
  });
  const current = options.find((option) => option.value === value);
  return (
    <label className={styles.column} data-error-anchor>
      {label}
      <Combobox
        store={box}
        keepMounted
        onOptionSubmit={(next) => {
          box.closeDropdown();
          if (next !== value) onChange(next);
        }}
      >
        <Combobox.Target
          targetType="button"
          withExpandedAttribute
          {...(!navigating && {
            'aria-activedescendant': box.dropdownOpened && current ? selectedId : undefined,
          })}
        >
          <input
            role="combobox"
            readOnly
            name={name}
            data-field={field}
            aria-required={!!placeholder}
            aria-describedby={hint}
            className={current?.sample ? styles.illustrated : undefined}
            value={current?.label ?? (value ? value + ' · недоступно' : (placeholder ?? ''))}
            onKeyDown={(event) => {
              if (box.dropdownOpened && (event.key === 'ArrowDown' || event.key === 'ArrowUp'))
                setNavigating(true);
            }}
            onClick={() => box.toggleDropdown()}
            onBlur={() => box.closeDropdown()}
          />
        </Combobox.Target>
        {current?.sample && (
          <span className={styles.currentSample} aria-hidden>
            {current.sample}
          </span>
        )}
        <ChevronDown size={15} aria-hidden />
        <Combobox.Dropdown className={menu.commands}>
          <Combobox.Options aria-label={label}>
            {box.dropdownOpened &&
              options.map((option) => (
                <Combobox.Option
                  key={option.value}
                  id={option === current ? selectedId : undefined}
                  value={option.value}
                  selected={option === current}
                  aria-selected={option === current}
                  className={styles.choice}
                >
                  {option.sample}
                  {option.label}
                </Combobox.Option>
              ))}
          </Combobox.Options>
        </Combobox.Dropdown>
      </Combobox>
    </label>
  );
}
