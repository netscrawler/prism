import { useMutation, useIsMutating } from '@tanstack/react-query';
import { CircleCheck } from 'lucide-react';
import { useState } from 'react';
import { useSession, useSessionState } from '../../../entities/session';
import { kindNames, readConnection } from '../../../features/connection-form';
import type { Connection } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { availableConnections, changeConsent } from '../api/consents';

const success = {
  publish: 'Публикация разрешена.',
  write: 'Запись разрешена.',
  revoke: 'Разрешения отозваны.',
};

function destination({ kind, postgres, properties }: Connection) {
  if (postgres)
    return postgres.host + ':' + postgres.port + ' / ' + (postgres.database || postgres.user);
  if (kind === 'prometheus' && properties.grafana)
    return [properties.grafana, properties.datasource_uid].join(' / ');
  return String(
    properties.base_url ||
      properties.url ||
      properties.JiraHost ||
      properties.domain ||
      kindNames[kind],
  );
}

export function Consents({ id, reload }: { id: string; reload: () => void }) {
  const { version, state, clearFailure } = useSessionState();
  const admin = useSession().role === 'admin';
  const [selected, select] = useState('');
  const [revoke, confirmRevoke] = useState(false);
  const path = '/api/v1/connections';
  const denied = state.failure?.path === path;
  const list = useSourceQuery(['consent-connections', version], !denied, (signal) =>
    availableConnections(admin, signal),
  );
  const detail = useSourceQuery(['consent-connection', version, selected], !!selected, (signal) =>
    readConnection(selected, signal),
  );
  const mutationKey = ['dataset-consent', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const write = useMutation({
    mutationKey,
    mutationFn: (action: keyof typeof success) =>
      changeConsent(id, selected, detail.data!.etag, action),
    retry: false,
    onSuccess: () => reload(),
  });
  const item = detail.isFetching || detail.error ? undefined : detail.data?.connection;
  return (
    <section>
      <h3>Разрешения подключений</h3>
      {denied ? (
        <button onClick={() => clearFailure(path)}>Повторить загрузку подключений</button>
      ) : list.error ? (
        <Failure error={list.error} retry={() => list.refetch()} />
      ) : !list.data ? (
        <p role="status">Загружаем подключения…</p>
      ) : !list.data.length ? (
        <p role="status">Нет подключений для согласования.</p>
      ) : (
        <div className={styles.filters}>
          <label>
            Подключение
            <select
              value={selected}
              disabled={pending}
              onChange={(event) => {
                write.reset();
                select(event.currentTarget.value);
              }}
            >
              <option value="">Выберите подключение</option>
              {list.data.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} · {kindNames[c.kind]}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
      {detail.error && <Failure error={detail.error} retry={() => detail.refetch()} />}
      {detail.isFetching && <p role="status">Проверяем подключение…</p>}
      {item && item.id !== selected && <p role="alert">Не удалось проверить подключение.</p>}
      {item && item.id === selected && (
        <>
          <p>
            {item.name} · {destination(item)}
          </p>
          <div className={styles.row}>
            <button disabled={pending || !!write.error} onClick={() => write.mutate('publish')}>
              Разрешить публикацию
            </button>
            {item.kind === 'postgres' && item.properties.read_only === false && (
              <button disabled={pending || !!write.error} onClick={() => write.mutate('write')}>
                Разрешить запись
              </button>
            )}
            <button disabled={pending} onClick={() => confirmRevoke(true)}>
              Отозвать разрешения
            </button>
          </div>
          {write.data && (
            <p role="status">
              <CircleCheck size={15} aria-hidden /> {success[write.data]}
            </p>
          )}
          {write.error && (
            <>
              <Failure error={write.error} />
              <button
                onClick={() => {
                  write.reset();
                  void detail.refetch();
                }}
              >
                Перечитать подключение
              </button>
            </>
          )}
          {revoke && (
            <Confirm
              title={'Отозвать разрешения для «' + item.name + '»?'}
              action="Отозвать"
              onCancel={() => confirmRevoke(false)}
              onConfirm={() => {
                confirmRevoke(false);
                write.mutate('revoke');
              }}
            >
              <p>
                Набор потеряет разрешения на публикацию и запись. Если он использует подключение,
                выполнение и чтение сохранённых данных будут заблокированы.
              </p>
            </Confirm>
          )}
        </>
      )}
    </section>
  );
}
