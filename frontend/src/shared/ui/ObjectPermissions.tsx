import type { AccessOption, ObjectRights, ObjectAccessWrite } from '../api';
import styles from './ObjectPermissions.module.css';

const categories = [
  ['owner', 'Владелец'],
  ['groups', 'Выбранные группы'],
  ['everyone', 'Все пользователи'],
] as const;
const rights = [
  ['view', 'Просматривать'],
  ['use', 'Использовать'],
  ['edit', 'Изменять'],
] as const;

type Props = {
  value: ObjectAccessWrite;
  everyoneLimit?: ObjectRights;
  owners: AccessOption[];
  groups: AccessOption[];
  onChange: (next: ObjectAccessWrite) => void;
};

export function ObjectPermissions({ value, owners, groups, everyoneLimit, onChange }: Props) {
  const missingOwner = !owners.some((owner) => owner.id === value.owner_id);
  const missingGroups = value.group_ids.filter((id) => !groups.some((group) => group.id === id));
  const options = [
    ...groups,
    ...missingGroups.map((id, index) => ({ id, name: 'Недоступная группа № ' + (index + 1) })),
  ];
  return (
    <div className={styles.permissions}>
      <label>
        Владелец
        <select
          name="owner_id"
          value={value.owner_id}
          aria-invalid={missingOwner}
          onChange={(e) => onChange({ ...value, owner_id: e.target.value })}
        >
          {missingOwner && (
            <option disabled value={value.owner_id}>
              Пользователь недоступен
            </option>
          )}
          {owners.map(({ id, name }) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
      </label>
      <p>
        Права складываются в пределах роли. Общие права действуют и для владельца, и для участников
        выбранных групп.
      </p>
      {missingOwner && <p role="alert">Выберите другого владельца.</p>}
      {missingGroups.length > 0 && <p role="alert">Снимите отметки с недоступных групп.</p>}
      {categories.map(([category, title]) => (
        <fieldset key={category} name={category} tabIndex={-1}>
          <legend>{title}</legend>
          <div className={styles.options}>
            {rights.map(([right, label]) => (
              <label key={right}>
                <input
                  type="checkbox"
                  aria-label={title + ' · ' + label}
                  disabled={
                    (category === 'owner' && right !== 'use') ||
                    (category === 'everyone' &&
                      !!everyoneLimit &&
                      !everyoneLimit[right] &&
                      !value.everyone[right])
                  }
                  checked={value[category][right]}
                  onChange={(e) =>
                    onChange({
                      ...value,
                      [category]: { ...value[category], [right]: e.target.checked },
                    })
                  }
                />
                {label}
              </label>
            ))}
          </div>
          {category === 'groups' &&
            (options.length ? (
              <fieldset
                className={styles.options}
                name="group_ids"
                tabIndex={-1}
                aria-label="Группы"
              >
                {options.map(({ id, name }) => (
                  <label key={id}>
                    <input
                      type="checkbox"
                      checked={value.group_ids.includes(id)}
                      aria-invalid={missingGroups.includes(id)}
                      onChange={(e) =>
                        onChange({
                          ...value,
                          group_ids: e.target.checked
                            ? [...value.group_ids, id]
                            : value.group_ids.filter((item) => item !== id),
                        })
                      }
                    />
                    {name}
                  </label>
                ))}
              </fieldset>
            ) : (
              <p>Нет доступных групп.</p>
            ))}
        </fieldset>
      ))}
    </div>
  );
}
