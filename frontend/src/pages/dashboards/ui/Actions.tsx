import { useMutation } from '@tanstack/react-query';
import { useContext, useState } from 'react';
import { useNavigate } from 'react-router';
import {
  archiveDashboard,
  duplicateDashboard,
  publishDashboard,
  readError,
  rollbackDashboard,
  saveDashboardAccess,
  type DashboardAccessWrite,
  type DashboardLevel,
} from '../../../shared/api';
import { linkTo, UnsavedResourceContext } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { Access } from './Access';
import { History } from './History';

type Props = { id: string; level: DashboardLevel; etag: string; reload: () => void };
type Command = 'publish' | 'archive' | 'duplicate' | number | DashboardAccessWrite;

async function execute(id: string, etag: string, command: Command) {
  const options = { path: { id }, headers: { 'If-Match': etag } };
  if (command === 'duplicate') {
    const result = await duplicateDashboard(options);
    if (!result.data) throw readError(result);
    return linkTo('/dashboards/:id', { id: result.data.id }) + '?edit=1';
  }
  const result =
    typeof command === 'number'
      ? await rollbackDashboard({ ...options, path: { id, version: command } })
      : typeof command === 'object'
        ? await saveDashboardAccess({ ...options, body: command })
        : command === 'archive'
          ? await archiveDashboard(options)
          : await publishDashboard(options);
  if (!result.response?.ok) throw readError(result);
  if (command === 'archive') return '/dashboards';
}

export function Actions({ id, level, etag, reload }: Props) {
  const navigate = useNavigate();
  const [dirty] = useContext(UnsavedResourceContext);
  const [confirm, setConfirm] = useState<number | 'archive'>();
  const write = useMutation<string | undefined, ReturnType<typeof readError>, Command>({
    mutationKey: ['dashboard-command', id],
    mutationFn: (command) => execute(id, etag, command),
    retry: false,
    onSuccess: (target) => {
      if (target) void navigate(target);
      else reload();
    },
  });
  const manage = level === 'manage';
  const publish = manage || level === 'publish';
  const conflict = write.error?.code === 'version_conflict';
  const blocked = !!dirty || conflict;
  return (
    <section className={styles.page} inert={write.isPending}>
      <div className={styles.row}>
        <h2>Публикации</h2>
        <button disabled={blocked} onClick={() => write.mutate('duplicate')}>
          Создать копию
        </button>
        {publish && (
          <button
            className={styles.create}
            disabled={blocked}
            onClick={() => write.mutate('publish')}
          >
            Опубликовать
          </button>
        )}
      </div>
      {write.isPending && <p role="status">Выполняем действие…</p>}
      {write.error && <Failure error={write.error} onUnavailable={reload} />}
      {conflict && (
        <button disabled={!!dirty} onClick={reload}>
          Перечитать дашборд
        </button>
      )}
      {dirty && <p role="status">Сохраните или отмените изменения прав.</p>}
      <div className={manage ? styles.columns : undefined}>
        <History
          id={id}
          reload={reload}
          rollback={publish ? setConfirm : undefined}
          blocked={blocked}
        />
        {manage && (
          <aside>
            <Access id={id} etag={etag} reload={reload} save={write.mutate} conflict={conflict} />
            <button
              className={styles.delete}
              disabled={blocked}
              onClick={() => setConfirm('archive')}
            >
              Архивировать дашборд
            </button>
          </aside>
        )}
      </div>
      {confirm !== undefined && (
        <Confirm
          title={
            confirm === 'archive' ? 'Архивировать дашборд?' : 'Восстановить версию ' + confirm + '?'
          }
          action={confirm === 'archive' ? 'Архивировать' : 'Восстановить и опубликовать'}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined);
            write.mutate(confirm);
          }}
        >
          {confirm === 'archive'
            ? 'Дашборд исчезнет из каталога и станет недоступен по ссылке.'
            : 'Версия заменит текущий черновик и будет опубликована заново.'}
        </Confirm>
      )}
    </section>
  );
}
