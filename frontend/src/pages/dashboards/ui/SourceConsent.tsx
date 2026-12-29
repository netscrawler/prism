import { useMutation } from '@tanstack/react-query';
import { useSession } from '../../../entities/session';
import {
  availableConnections,
  destination,
  readConnection,
} from '../../../features/connection-form';
import {
  approveDashboardConnection,
  approveDashboardDataset,
  getDataset,
  readError,
} from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';

type Props = { dashboard: string; dashboardName?: string; source: string; connection?: string };

async function readTarget({ source, connection }: Props, admin: boolean) {
  if (connection) {
    const signal = new AbortController().signal;
    if (!admin && !(await availableConnections(false, signal)).some((item) => item.id === source))
      throw new Error('Доступ может разрешить владелец подключения или администратор.');
    const { connection: item, etag } = await readConnection(source, signal);
    if (item.id !== source || item.name !== connection)
      throw new Error('Проверьте выбранное подключение.');
    return { etag, label: 'Подключение «' + item.name + '» · ' + destination(item) };
  }
  const result = await getDataset({ path: { id: source } });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (result.data.id !== source || result.data.level !== 'manage' || !etag)
    throw new Error('Проверьте набор и права на управление им.');
  return { etag, label: 'Набор «' + result.data.name + '»' };
}

export function SourceConsent(props: Props) {
  const { dashboard: id, dashboardName, source, connection } = props;
  const admin = useSession().role === 'admin';
  const target = useMutation({ mutationFn: () => readTarget(props, admin), retry: false });
  const save = useMutation({
    mutationKey: ['dashboard-command', id],
    retry: false,
    mutationFn: async (etag: string) => {
      const headers = { 'If-Match': etag };
      const response = connection
        ? await approveDashboardConnection({ path: { id, connection_id: source }, headers })
        : await approveDashboardDataset({ path: { id, dataset_id: source }, headers });
      if (response.response?.status === 409)
        throw new Error('Источник изменился. Проверьте его заново.');
      if (response.response?.status !== 204) throw readError(response);
    },
  });
  const error = save.error ?? target.error;
  return (
    <>
      <button
        disabled={target.isPending || save.isPending}
        onClick={() => {
          save.reset();
          target.mutate();
        }}
      >
        Разрешить доступ дашборду
      </button>
      {target.isPending && <p role="status">Проверяем источник…</p>}
      {error && <Failure error={error} />}
      {save.isSuccess && <p role="status">Доступ дашборду разрешён.</p>}
      {target.data && (
        <Confirm
          title="Разрешить доступ к источнику?"
          action="Разрешить"
          onCancel={target.reset}
          onConfirm={() => {
            save.mutate(target.data!.etag);
            target.reset();
          }}
        >
          <p>
            {target.data.label} ({source})
          </p>
          <p>
            Дашборд {dashboardName && '«' + dashboardName + '»'} ({id}) сможет использовать источник
            во всех панелях. Зрителям не понадобится личный доступ к источнику.
          </p>
        </Confirm>
      )}
    </>
  );
}
