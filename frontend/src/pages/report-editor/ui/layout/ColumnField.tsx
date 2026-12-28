import { Combobox, useCombobox } from '@mantine/core';
import { ChevronDown } from 'lucide-react';
import { useId } from 'react';
import menu from '../../../../shared/ui/NameFilter.module.css';
import styles from './Layout.module.css';
import type { BlockProps } from './fields';

type Props = {
  editor: BlockProps;
  label: string;
  path?: (string | number)[];
  table?: string;
  value: unknown;
  optional?: boolean;
  placeholder?: string;
  issue?: string;
  onChange?: (value: string) => void;
};

export function columnIssue(columns: string[] | undefined, name: string) {
  if (name && columns?.length && !columns.includes(name))
    return 'Поле «' + name + '» отсутствует в таблице.';
}

export function ColumnField({
  editor,
  label,
  path,
  table = String(editor.block.table ?? ''),
  value,
  optional,
  placeholder,
  issue,
  onChange,
}: Props) {
  const box = useCombobox({ onDropdownClose: () => box.resetSelectedOption() });
  const id = useId();
  const columns = editor.fieldsByTable.get(table);
  const name = String(value ?? '');
  const error = issue || columnIssue(columns, name);
  function update(next: string, typing = false) {
    if (onChange) onChange(next);
    else if (path) editor.set(path, optional && !next ? undefined : next, typing);
  }
  const input = (
    <input
      name={path?.join('/')}
      role={columns?.length ? 'combobox' : undefined}
      aria-autocomplete={columns?.length ? 'list' : undefined}
      aria-invalid={!!error}
      aria-describedby={error ? id : undefined}
      required={!optional}
      placeholder={placeholder}
      value={name}
      onClick={() => box.openDropdown()}
      onBlur={() => box.closeDropdown()}
      onChange={(event) => {
        update(event.target.value, true);
        box.closeDropdown();
      }}
    />
  );
  return (
    <div>
      <label data-error-anchor className={styles.column}>
        {label}
        {columns?.length ? (
          <Combobox
            store={box}
            keepMounted={false}
            middlewares={{ size: true }}
            onOptionSubmit={(field) => {
              update(field);
              box.closeDropdown();
            }}
          >
            <Combobox.Target withExpandedAttribute>{input}</Combobox.Target>
            <ChevronDown size={15} aria-hidden />
            <Combobox.Dropdown className={menu.commands}>
              <Combobox.Options aria-label={'Варианты · ' + label.toLowerCase()}>
                {box.dropdownOpened &&
                  columns.map((field) => (
                    <Combobox.Option key={field} value={field}>
                      {field}
                    </Combobox.Option>
                  ))}
              </Combobox.Options>
            </Combobox.Dropdown>
          </Combobox>
        ) : (
          input
        )}
      </label>
      {error && (
        <span id={id} role="alert" className={styles.error}>
          Блок «{String(editor.block.id)}». {error}
        </span>
      )}
    </div>
  );
}
