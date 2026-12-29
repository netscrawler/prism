import { useMutation } from '@tanstack/react-query';
import { useContext, useState } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { UnsavedResourceContext } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { type readDataset, removeDataset } from '../api/datasets';
import { levels } from '../model/levels';
import { Grants } from './Grants';
import { Consents } from './Consents';
import css from './Datasets.module.css';

type Props = {
  item: Awaited<ReturnType<typeof readDataset>>;
  reload: () => void;
  updateWarning: () => void;
};

export function Access({ item, reload, updateWarning }: Props) {
  const [dirty] = useContext(UnsavedResourceContext);
  const manage = item.level === 'manage';
  const navigate = useNavigate();
  const { state } = useLocation();
  const [action, setAction] = useState<'Архивировать' | 'Удалить'>();
  const write = useMutation({
    mutationFn: (archive: boolean) => removeDataset(item.id, item.etag!, archive),
    retry: false,
  });
  const blocked =
    !item.etag ||
    (!!write.error && 'code' in write.error && write.error.code === 'version_conflict');
  return (
    <div className={css.access} inert={write.isPending}>
      <p>Ваш доступ — {levels[item.level]}</p>
      {manage && <Grants id={item.id} reload={reload} />}
      <Consents id={item.id} reload={updateWarning} />
      {manage && (
        <section>
          <div className={styles.row}>
            <button disabled={!!dirty || blocked} onClick={() => setAction('Архивировать')}>
              Архивировать набор
            </button>
            <button
              disabled={!!dirty || blocked}
              className={styles.delete}
              onClick={() => setAction('Удалить')}
            >
              Удалить набор
            </button>
          </div>
          {dirty && <p>Перед архивацией или удалением сохраните либо отмените изменения прав.</p>}
          {!item.etag && <p role="alert">Не удалось определить ревизию набора.</p>}
          {write.error && <Failure error={write.error} onUnavailable={reload} />}
          {blocked && (
            <button disabled={!!dirty} onClick={reload}>
              Перечитать набор
            </button>
          )}
          {action && (
            <Confirm
              title={action + ' набор «' + item.name + '»?'}
              action={action}
              onCancel={() => setAction(undefined)}
              onConfirm={() => {
                setAction(undefined);
                write.mutate(action === 'Архивировать', {
                  onSuccess: () => navigate('/datasets', { replace: true, state }),
                });
              }}
            >
              {action === 'Архивировать'
                ? 'Набор исчезнет из каталога.'
                : 'Набор будет удалён без возможности восстановления.'}
            </Confirm>
          )}
        </section>
      )}
    </div>
  );
}
