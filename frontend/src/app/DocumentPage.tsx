import { useQuery } from '@tanstack/react-query';
import { Transfer } from './Transfer';
import { useLayoutEffect } from 'react';
import { loadBase, newBase, useDraft, dirty } from '../entities/report-draft';
import { useSessionState, useSession } from '../entities/session';
import { ReportActions } from '../entities/report';
import { usePageError } from '../shared/routes';
import { Editor } from './Router';

export function DocumentPage({ id }: { id?: string }) {
  const { draft, dispatch } = useDraft();
  const { state, clearFailure, version } = useSessionState();
  const owner = useSession().id;

  const path = id ? '/api/v1/reports/' + id : '/api/v1/reports';
  const denied = state.failure?.path === path && state.failure.code !== 'csrf_failed';
  const { data, error, refetch, isFetching, isFetchedAfterMount } = useQuery({
    queryKey: ['draft-base', version, id],
    queryFn: ({ signal }) => (id ? loadBase(id, signal) : newBase()),
    enabled: !denied,
    gcTime: 0,
    retry: false,
  });
  usePageError(error, denied);
  const base = isFetchedAfterMount ? data : undefined;
  const lost =
    denied || (error && 'status' in error && (error.status === 403 || error.status === 404));
  const same = draft && draft.base.id === id;
  const changed =
    base &&
    same &&
    (draft.base.revision !== base.revision ||
      draft.base.etag !== base.etag ||
      draft.base.version !== base.version ||
      draft.base.archived !== base.archived);
  const replace = !same || (changed && !dirty(draft) && !draft.past.length && !draft.future.length);
  useLayoutEffect(() => {
    if (lost) dispatch({ type: 'clear' });
    else if (base && replace) dispatch({ type: 'open', base, owner });
  }, [lost, base, replace, dispatch, owner]);
  if (denied || error || !base || replace)
    return (
      <>
        <ReportActions />
        {denied ? (
          <button type="button" onClick={() => clearFailure(path)}>
            Повторить
          </button>
        ) : error ? (
          <>
            <p role="alert">{error.message}</p>
            <button type="button" onClick={() => void refetch()}>
              Повторить
            </button>
          </>
        ) : (
          <p role="status">Загружаем документ…</p>
        )}
      </>
    );
  return (
    <>
      {changed && (
        <p role="alert">
          Отчёт на сервере изменился. Ревизия черновика — {draft.base.revision}, текущая —{' '}
          {base.revision}.{' '}
          {base.archived ? (
            'Отчёт в архиве.'
          ) : (
            <button
              onClick={() =>
                dispatch({ type: 'transfer', value: { etag: base.etag, choices: new Map() } })
              }
            >
              Перенести правки
            </button>
          )}
        </p>
      )}
      {changed && draft.transfer && !base.archived && (
        <Transfer
          key={base.etag}
          pending={isFetching}
          draft={draft}
          base={base}
          onClose={() => dispatch({ type: 'transfer' })}
        />
      )}
      <Editor actions={base.actions} conflict={!!changed || isFetching} readOnly={base.archived} />
    </>
  );
}
