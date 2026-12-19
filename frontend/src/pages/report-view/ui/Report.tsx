import { useQuery } from '@tanstack/react-query';
import {
  ArrowLeft,
  ChevronRight,
  CircleAlert,
  FileDown,
  LoaderCircle,
  PanelsTopLeft,
  PauseCircle,
} from 'lucide-react';
import { useLayoutEffect, useRef } from 'react';
import { createPortal } from 'react-dom';
import { Link, useLocation, useNavigate } from 'react-router';
import { readReport, selectOutput } from '../../../entities/report';
import { can, useSession, useSessionState } from '../../../entities/session';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from './Report.module.css';

export function Report({
  id,
  node,
  trail,
}: {
  id: string;
  node?: string;
  trail: HTMLSpanElement | null;
}) {
  const { state: location, key } = useLocation();
  const navigate = useNavigate();
  const { state, version, clearFailure } = useSessionState();
  const full = can(useSession(), 'edit_reports');
  const path = '/api/v1/reports/' + id;
  const denied = state.failure?.path === path;
  const { data, error, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['report', version, id, key],
    queryFn: ({ signal }) => readReport(id, full, signal),
    retry: false,
    enabled: !denied,
    gcTime: 0,
  });
  const selected = data && selectOutput(data.outputs, node, location?.file);
  const selectedLink = useRef<HTMLAnchorElement>(null);
  const missing = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    if (location?.focusOutput && isFetchedAfterMount)
      (selectedLink.current ?? missing.current)?.focus();
  }, [location, isFetchedAfterMount]);
  const back = (
    <>
      <ArrowLeft size={15} aria-hidden />К каталогу
    </>
  );
  return (
    <div className={styles.report}>
      {location?.fromCatalog ? (
        <button type="button" onClick={() => void navigate(-1)}>
          {back}
        </button>
      ) : (
        <Link className={styles.back} to="/reports">
          {back}
        </Link>
      )}
      {denied ? (
        <button type="button" onClick={() => clearFailure(path)}>
          Повторить
        </button>
      ) : error ? (
        <>
          <p role="alert">
            <CircleAlert size={15} aria-hidden /> {error.message}
          </p>
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
          <button type="button" onClick={() => void refetch()}>
            Повторить
          </button>
        </>
      ) : !data || !isFetchedAfterMount ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем отчёт…
        </p>
      ) : (
        <>
          {trail &&
            createPortal(
              <>
                <span className={styles.parent}>
                  Отчёты <ChevronRight size={13} aria-hidden />
                </span>{' '}
                {data.title}
              </>,
              trail,
            )}
          <header>
            <h2>{data.title}</h2>
            <code>{data.name}</code>
          </header>
          {(data.archived || !data.active) && (
            <p role="status">
              <PauseCircle size={15} aria-hidden />{' '}
              {data.archived ? 'Отчёт в архиве.' : 'Отчёт выключен.'} Запуск недоступен.
            </p>
          )}
          <nav className={styles.outputs} aria-label="Выходы отчёта">
            {data.outputs.map((output) => (
              <Link
                key={output.node_id}
                ref={output === selected ? selectedLink : undefined}
                replace
                to={
                  output.dashboard
                    ? linkTo('/reports/:id/dashboards/:node', { id, node: output.node_id })
                    : linkTo('/reports/:id', { id })
                }
                state={{
                  focusOutput: true,
                  fromCatalog: location?.fromCatalog,
                  file: output.dashboard ? undefined : output.node_id,
                }}
                aria-current={output === selected ? 'page' : undefined}
              >
                <span>
                  {output.title} <code>{output.node_id}</code>
                </span>
                <small>{output.formats.join(', ').toUpperCase()}</small>
              </Link>
            ))}
          </nav>
          {!selected ? (
            <p role="alert" ref={missing} tabIndex={-1}>
              <CircleAlert size={15} aria-hidden /> Выбранный выход недоступен.
            </p>
          ) : (
            data.active &&
            !data.archived && (
              <p role="status">
                {selected.dashboard ? (
                  <>
                    <PanelsTopLeft size={15} aria-hidden /> Просмотр HTML
                  </>
                ) : (
                  <>
                    <FileDown size={15} aria-hidden /> Получение
                  </>
                )}{' '}
                · {selected.title} · {selected.formats.join(', ').toUpperCase()}
              </p>
            )
          )}
        </>
      )}
    </div>
  );
}
