import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, FileText, LayoutDashboard, LoaderCircle, Pin, PinOff } from 'lucide-react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { readError, setHomePin, type HomeItem } from '../../../shared/api';
import { usePageError } from '../../../shared/routes';
import { readHome } from '../api/home';
import styles from './Home.module.css';

export function Home() {
  const { version, state, clearFailure } = useSessionState();
  const client = useQueryClient();
  const queryKey = ['home', version];
  const denied = state.failure?.path === '/api/v1/home';
  const home = useQuery({
    queryKey,
    queryFn: ({ signal }) => readHome(signal),
    enabled: !denied,
    retry: false,
    gcTime: 0,
    networkMode: 'always',
  });
  usePageError(home.error, denied);
  const pin = useMutation({
    networkMode: 'always',
    gcTime: 0,
    mutationFn: async ({ report_id, node_id, pinned }: HomeItem) => {
      clearFailure('/api/v1/home/pin');
      const result = await setHomePin({ body: { report_id, node_id, pinned: !pinned } });
      if (result.response?.status !== 204) throw readError(result);
    },
    onSettled: () => client.invalidateQueries({ queryKey }),
  });

  if (denied || home.error)
    return (
      <>
        {!denied && (
          <p role="alert">
            <CircleAlert size={15} aria-hidden /> {home.error?.message}
          </p>
        )}
        <button
          type="button"
          onClick={() => (denied ? clearFailure('/api/v1/home') : void home.refetch())}
        >
          Повторить
        </button>
      </>
    );
  if (!home.data || !home.isFetchedAfterMount)
    return (
      <p role="status">
        <LoaderCircle size={15} aria-hidden /> Загружаем главную…
      </p>
    );

  function tile(item: HomeItem & { href: string }) {
    const { href, title, node_id: node, report_title, pinned } = item;
    const Icon = node ? LayoutDashboard : FileText;
    const Action = pinned ? PinOff : Pin;
    const label = (pinned ? 'Открепить ' : 'Закрепить ') + title + (node ? ' · ' + node : '');
    return (
      <li key={href}>
        <Link to={href}>
          <span>
            <Icon size={15} aria-hidden /> {node ? 'Дашборд · ' + node : 'Отчёт'}
          </span>
          <strong>{title}</strong>
          {node && report_title !== title && <span>{report_title}</span>}
        </Link>
        <button
          type="button"
          aria-label={label}
          title={label}
          disabled={pin.isPending || home.isFetching}
          onClick={() => pin.mutate(item)}
        >
          <Action size={15} aria-hidden />
        </button>
      </li>
    );
  }

  return (
    <div className={styles.home}>
      <h1>Главная</h1>
      {pin.error && (
        <p role="alert">
          <CircleAlert size={15} aria-hidden /> Не удалось изменить закрепление. {pin.error.message}
        </p>
      )}
      {(['pinned', 'recent'] as const).map((group) => {
        const items = home.data[group];
        return (
          <section key={group} aria-labelledby={group}>
            <h2 id={group}>{group === 'pinned' ? 'Закреплённые' : 'Недавние'}</h2>
            {!items.length ? (
              <p>
                {group === 'pinned' ? (
                  'Закрепите отчёт или дашборд из недавних.'
                ) : (
                  <>
                    Откройте отчёт в <Link to="/reports">каталоге</Link>, чтобы он появился здесь.
                  </>
                )}
              </p>
            ) : (
              <ul>{items.map(tile)}</ul>
            )}
          </section>
        );
      })}
    </div>
  );
}
