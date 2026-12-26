import type { AccessOption, ObjectAccessWrite, ObjectRights } from '../api';
import { RevisionReview } from './RevisionReview';
import styles from './Resource.module.css';

type Access = {
  etag: string;
  values: ObjectAccessWrite;
  available_groups: AccessOption[];
  available_owners: AccessOption[];
};

function rights(value: ObjectRights) {
  return (
    [value.view && 'Просматривать', value.use && 'Использовать', value.edit && 'Изменять']
      .filter(Boolean)
      .join(', ') || 'Нет прав'
  );
}

export function normalized(values: ObjectAccessWrite) {
  return { ...values, group_ids: [...values.group_ids].sort() };
}

export function describe(values: ObjectAccessWrite, source: Access) {
  const name = source.available_owners.find((o) => o.id === values.owner_id)?.name;
  const groups = normalized(values).group_ids.map((id) =>
    JSON.stringify(source.available_groups.find((g) => g.id === id)?.name ?? 'Группа недоступна'),
  );
  return {
    owner_id: name ?? 'Пользователь недоступен',
    owner: rights(values.owner),
    group_ids: groups.join(', ') || 'Нет групп',
    groups: rights(values.groups),
    everyone: rights(values.everyone),
  };
}
const labels = {
  owner_id: 'Владелец',
  owner: 'Права владельца',
  group_ids: 'Группы',
  groups: 'Права групп',
  everyone: 'Все пользователи',
};

export function PermissionConflict({
  draft,
  data,
  disabled,
  change,
}: {
  draft: { base: Access; values: ObjectAccessWrite };
  data: Access;
  disabled: boolean;
  change: (value: ObjectAccessWrite) => void;
}) {
  const { values } = draft;

  const before = describe(draft.base.values, draft.base);
  const local = describe(values, draft.base);
  const server = describe(data.values, data);
  const keys = Object.keys(labels) as (keyof ObjectAccessWrite)[];
  return (
    <section className={styles.conflict}>
      <h3>Сравните изменения доступа</h3>
      <RevisionReview
        key={data.etag}
        fields={keys
          .filter((k) => before[k] !== local[k] || before[k] !== server[k])
          .map((k) => ({
            key: k,
            label: labels[k],
            before: before[k],
            local: local[k],
            server: server[k],
          }))}
        disabled={disabled}
        onDiscard={() => change(data.values)}
        onApply={(selected) =>
          change({
            ...data.values,
            ...Object.fromEntries(keys.filter((k) => selected.has(k)).map((k) => [k, values[k]])),
          })
        }
      />
    </section>
  );
}
