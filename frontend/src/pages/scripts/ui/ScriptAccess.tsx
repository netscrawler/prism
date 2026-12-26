import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useState } from 'react';
import {
  fieldSummary,
  remainingFailure,
  type ScriptAccessWrite,
  type ObjectRights,
} from '../../../shared/api';
import { ObjectPermissions } from '../../../shared/ui/ObjectPermissions';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { RevisionReview } from '../../../shared/ui/RevisionReview';
import form from '../../../shared/ui/ResourceForm.module.css';
import styles from '../../../shared/ui/Resource.module.css';
import { readAccess, saveAccess, type Failure } from '../api/scripts';

type Props = {
  id: string;
  name: string;
  active: boolean;
  onDirty: (value: boolean) => void;
  onUnavailable: (value: boolean) => void;
  onClose: (saved: boolean) => void;
};
type Access = Awaited<ReturnType<typeof readAccess>>;

function rights(value: ObjectRights) {
  return (
    [value.view && 'Просматривать', value.use && 'Использовать', value.edit && 'Изменять']
      .filter(Boolean)
      .join(', ') || 'Нет прав'
  );
}

function normalized(values: ScriptAccessWrite) {
  return { ...values, group_ids: [...values.group_ids].sort() };
}

function describe(values: ScriptAccessWrite, source: Access) {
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

export function ScriptAccess({ id, name, active, onDirty, onUnavailable, onClose }: Props) {
  const access = useQuery({
    queryKey: ['script-access', id],
    queryFn: ({ signal }) => readAccess(id, signal),
    enabled: active,
    retry: false,
    gcTime: 0,
  });
  const [draft, setDraft] = useState<{ base: Access; values: ScriptAccessWrite }>();
  const [confirm, setConfirm] = useState<'reset' | 'transfer'>();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure>();
  const { data, error, isFetching } = access;
  useLayoutEffect(() => {
    onDirty(!!draft);
    return () => onDirty(false);
  }, [draft, onDirty]);
  useLayoutEffect(() => {
    if (!error || !('status' in error)) return;
    if (error.status === 404) onUnavailable(true);
    if (error.status === 403) onClose(false);
  }, [error, onUnavailable, onClose]);
  if (error)
    return (
      <div role="alert">
        {error.message}
        <button onClick={() => void access.refetch()}>Повторить загрузку</button>
      </div>
    );
  if (!data || isFetching) return <p role="status">Загружаем права…</p>;
  const values = draft?.values ?? data.values;
  const transfer = values.owner_id !== data.values.owner_id;
  const conflict = draft && draft.base.etag !== data.etag;
  const disabled = busy || !active;
  const valid =
    data.available_owners.some((o) => o.id === values.owner_id) &&
    values.group_ids.every((id) => data.available_groups.some((g) => g.id === id));
  const change = (next: ScriptAccessWrite) => {
    setFailure(remainingFailure(failure, values, next));
    setDraft(
      JSON.stringify(normalized(next)) === JSON.stringify(normalized(data.values))
        ? undefined
        : { base: data, values: next },
    );
  };
  async function submit() {
    setConfirm(undefined);
    if (!draft || !valid || disabled || conflict) return;
    setBusy(true);
    try {
      await saveAccess(id, draft.base.etag, draft.values);
      onClose(true);
    } catch (error) {
      const problem = error as Failure;
      if (problem.status === 404) return onUnavailable(true);
      if (problem.status === 403 && problem.error !== 'csrf_failed') return onClose(false);
      setFailure(problem);
      if (
        problem.status === 409 ||
        problem.status === 422 ||
        problem.status === 428 ||
        !problem.status ||
        problem.status >= 500
      )
        await access.refetch();
    } finally {
      setBusy(false);
    }
  }
  if (conflict) {
    const before = describe(draft.base.values, draft.base);
    const local = describe(values, draft.base);
    const server = describe(data.values, data);
    const keys = Object.keys(labels) as (keyof ScriptAccessWrite)[];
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
  return (
    <form
      className={form.form}
      aria-label="Доступ к скрипту"
      onSubmit={(e) => {
        e.preventDefault();
        if (transfer) setConfirm('transfer');
        else void submit();
      }}
    >
      <fieldset disabled={disabled}>
        <p>
          Для правки нужны просмотр и изменение. Использование позволяет выбрать скрипт в отчёте без
          доступа к коду.
        </p>
        {failure && <CommandError failure={failure} />}
        {failure?.fields.map((field, i) => (
          <button
            type="button"
            key={i}
            onClick={(e) => {
              const target = e.currentTarget.form?.elements.namedItem(
                (field.path || field.field || '').replace(/^\//, '').split('/')[0] ?? '',
              );
              if (target instanceof HTMLElement) target.focus();
            }}
          >
            {fieldSummary(field)}
          </button>
        ))}
        <ObjectPermissions
          value={values}
          owners={data.available_owners}
          groups={data.available_groups}
          onChange={change}
        />
        {draft && <p>Изменения доступа ещё не действуют.</p>}
        <div className={form.actions}>
          <button className={form.save} disabled={!draft || !valid}>
            Сохранить доступ
          </button>
          <button type="button" disabled={!draft} onClick={() => setConfirm('reset')}>
            Сбросить
          </button>
        </div>
      </fieldset>
      {confirm === 'reset' && active && (
        <Confirm
          title={'Сбросить изменения доступа к скрипту «' + name + '»?'}
          action="Сбросить изменения"
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined);
            setFailure(undefined);
            setDraft(undefined);
          }}
        >
          Несохранённые назначения будут потеряны. Останутся действующие права.
        </Confirm>
      )}
      {confirm === 'transfer' && transfer && active && valid && (
        <Confirm
          title={
            'Передать скрипт «' + name + '» пользователю «' + describe(values, data).owner_id + '»?'
          }
          action="Передать скрипт"
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => void submit()}
        >
          Вы потеряете управление доступом. Останутся только общие права и права ваших групп.
        </Confirm>
      )}
    </form>
  );
}
