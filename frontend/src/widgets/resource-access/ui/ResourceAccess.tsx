import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useState } from 'react';
import { fieldSummary, remainingFailure, type ObjectAccessWrite } from '../../../shared/api';
import { ObjectPermissions } from '../../../shared/ui/ObjectPermissions';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { PermissionConflict, describe, normalized } from '../../../shared/ui/PermissionConflict';
import form from '../../../shared/ui/ResourceForm.module.css';

import { readAccess, saveAccess, type Failure, type Resource } from '../api/access';

const labels = {
  connection: ['подключению', 'подключение', 'в отчёте без доступа к настройкам.'],
  secret: ['секрету', 'секрет', 'в отчёте без доступа к хосту.'],
  script: ['скрипту', 'скрипт', 'в отчёте без доступа к коду.'],
  recipient: ['получателю', 'получателя', 'в отчёте или правиле без просмотра адреса.'],
  chat: ['чату', 'чат', 'для получателя без просмотра настроек чата.'],
  cron: ['расписанию', 'расписание', 'в отчёте без просмотра настроек.'],
  'alert-rule': ['правилу', 'правило', ''],
} as const;

type Props = {
  resource: Resource;
  id: string;
  name: string;
  active: boolean;
  onDirty: (value: boolean) => void;
  onUnavailable: (value: boolean) => void;
  onClose: (saved: boolean) => void;
};
type Access = Awaited<ReturnType<typeof readAccess>>;

export function ResourceAccess({
  resource,
  id,
  name,
  active,
  onDirty,
  onUnavailable,
  onClose,
}: Props) {
  const [subject, object, details] = labels[resource];
  const access = useQuery({
    queryKey: [resource + '-access', id],
    queryFn: ({ signal }) => readAccess(resource, id, signal),
    enabled: active,
    retry: false,
    gcTime: 0,
  });
  const [draft, setDraft] = useState<{ base: Access; values: ObjectAccessWrite }>();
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
  const change = (next: ObjectAccessWrite) => {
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
      await saveAccess(resource, id, draft.base.etag, draft.values);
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
  if (conflict)
    return <PermissionConflict data={data} draft={draft} disabled={disabled} change={change} />;
  return (
    <form
      className={form.form}
      aria-label={'Доступ к ' + subject}
      onSubmit={(e) => {
        e.preventDefault();
        if (transfer) setConfirm('transfer');
        else void submit();
      }}
    >
      <fieldset disabled={disabled}>
        <p>
          Для правки нужны просмотр и изменение.{' '}
          {details ? (
            <>
              Использование позволяет выбрать {object} {details}
            </>
          ) : (
            'Правило срабатывает автоматически. Охват зависит от прав владельца.'
          )}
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
          title={'Сбросить изменения доступа к ' + subject + ' «' + name + '»?'}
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
            'Передать ' +
            object +
            ' «' +
            name +
            '» пользователю «' +
            describe(values, data).owner_id +
            '»?'
          }
          action={'Передать ' + object}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => void submit()}
        >
          Прежнему владельцу останутся общие права и права его групп. Администраторы сохранят полный
          доступ.
        </Confirm>
      )}
    </form>
  );
}
