import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect } from 'react';
import { loadBase, newBase, useDraft, dirty } from '../entities/report-draft';
import { useSessionState, useSession } from '../entities/session';
import { RequestId } from '../shared/ui/RequestId';
import { Editor } from './Router';

export function DocumentPage({ id }: { id?: string }) {
  const { draft, dispatch } = useDraft();
  const { state, clearFailure, version } = useSessionState();
  const owner = useSession().id;
  const path = id ? '/api/v1/reports/' + id : '/api/v1/reports';
  const denied = state.failure?.path === path;
  const { data, error, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['draft-base', version, id],
    queryFn: ({ signal }) => (id ? loadBase(id, signal) : newBase()),
    enabled: !denied,
    gcTime: 0,
    retry: false,
  });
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
  if (denied)
    return (
      <button type="button" onClick={() => clearFailure(path)}>
        Повторить
      </button>
    );
  if (error)
    return (
      <>
        <p role="alert">{error.message}</p>
        {'requestId' in error && typeof error.requestId === 'string' && (
          <RequestId requestId={error.requestId} />
        )}
        <button type="button" onClick={() => void refetch()}>
          Повторить
        </button>
      </>
    );
  if (!base || replace) return <p role="status">Загружаем документ…</p>;
  return (
    <>
      {changed && (
        <p role="alert">
          Отчёт на сервере изменился. Ревизия черновика — {draft.base.revision}, текущая —{' '}
          {base.revision}. {base.archived ? 'Отчёт в архиве.' : ''}
        </p>
      )}
      <Editor readOnly={base.archived} />
    </>
  );
}
