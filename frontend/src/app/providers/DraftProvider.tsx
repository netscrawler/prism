import { useQueryClient } from '@tanstack/react-query';
import {
  useState,
  useRef,
  useEffect,
  useLayoutEffect,
  useReducer,
  type PropsWithChildren,
} from 'react';
import { useBlocker, useNavigate, useLocation } from 'react-router';
import { dirty, DraftContext, reducer } from '../../entities/report-draft';
import { can, useSessionState } from '../../entities/session';
import { routePattern, linkTo, UnsavedScriptContext } from '../../shared/routes';
import { Confirm } from '../../shared/ui/Confirm';

export function DraftProvider({ children }: PropsWithChildren) {
  const { state, version } = useSessionState();
  const client = useQueryClient();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [saveRequest, requestSave] = useState(0);
  const [stored, dispatch] = useReducer(reducer, null);
  const [comment, setComment] = useState('');
  useLayoutEffect(() => setComment(''), [stored?.owner, stored?.base.id, stored?.base.version]);
  const allowed =
    state.status === 'authenticated' &&
    can(state.me, 'edit_reports') &&
    state.me.id === stored?.owner;
  const draft = allowed ? stored : null;
  const current = useRef({ draft, version });
  useLayoutEffect(() => {
    current.current = { draft, version };
    if (!draft) requestSave(0);
  }, [draft, version]);
  const editorPath = draft?.base.id
    ? linkTo('/reports/:id/edit', { id: draft.base.id })
    : '/reports/new';
  const revoked = 'me' in state && !allowed;
  useLayoutEffect(() => {
    if (stored && revoked) dispatch({ type: 'clear' });
  }, [revoked, stored]);
  const scriptState = useState(false);
  const [scriptDirty] = scriptState;
  const [discardScript, setDiscardScript] = useState(false);
  const reportDirty = stored && dirty(stored);
  const unsaved = scriptDirty || reportDirty;
  useEffect(() => {
    if (!unsaved) return;
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
      event.returnValue = true;
    }
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [unsaved]);

  function leavesReport(pathname: string, id = stored?.base.id) {
    if (!reportDirty || revoked) return false;
    const next = routePattern(pathname);
    if (next === '/reports/:id/access' || next === '/reports/:id/links') return false;
    if (
      next?.startsWith('/connections') ||
      next?.startsWith('/secrets') ||
      next?.startsWith('/scripts')
    )
      return false;
    if (next === '/runs' || next === '/runs/:id') return false;
    if (next === '/reports/:id/versions' || next === '/reports/:id/versions/:version') return false;
    return pathname !== (id ? linkTo('/reports/:id/edit', { id }) : '/reports/new');
  }
  const askScript = scriptDirty && !discardScript;
  const blocker = useBlocker(({ nextLocation, historyAction }) => {
    if (nextLocation.pathname === '/login') return false;
    const created =
      historyAction === 'REPLACE' && pathname === '/scripts/new' && nextLocation.state?.created;
    return (
      (askScript && !created) || leavesReport(nextLocation.pathname, current.current.draft?.base.id)
    );
  });
  const askReport = blocker.state === 'blocked' && leavesReport(blocker.location.pathname);
  useEffect(() => {
    if (blocker.state !== 'blocked') setDiscardScript(false);
    else if (!askScript && !askReport) blocker.proceed();
  }, [blocker, askScript, askReport]);
  return (
    <DraftContext.Provider
      value={{
        draft,
        dispatch,
        comment,
        setComment,
        saveRequest,
        handledSaveRequest: () => requestSave(0),
        reload: () =>
          void client.refetchQueries({ queryKey: ['draft-base', version, draft?.base.id] }),
        saved(snapshot, base) {
          if (
            current.current.version !== version ||
            current.current.draft?.base !== snapshot.base ||
            !base.id
          )
            return;
          const queryKey = ['draft-base', version, base.id];
          void client.cancelQueries({ queryKey });
          client.setQueryData(queryKey, base);
          dispatch({ type: 'saved', snapshot, base });
          void client.invalidateQueries({ queryKey: ['report-catalog'] });
          if (!snapshot.base.id) {
            current.current.draft = { ...snapshot, base };
            void navigate(linkTo('/reports/:id/edit', { id: base.id }), { replace: true });
          }
        },
      }}
    >
      <UnsavedScriptContext.Provider value={scriptState}>{children}</UnsavedScriptContext.Provider>
      {askScript && blocker.state === 'blocked' && (
        <Confirm
          title="Отбросить изменения скрипта?"
          action="Отбросить"
          onConfirm={() => setDiscardScript(true)}
          onCancel={blocker.reset}
        >
          При переходе несохранённые изменения скрипта будут потеряны.
        </Confirm>
      )}
      {!askScript && askReport && draft && blocker.state === 'blocked' && (
        <Confirm
          title="Отбросить изменения отчёта?"
          action="Отбросить"
          secondary={
            <button
              type="button"
              onClick={() => {
                blocker.reset();
                requestSave(1);
                if (pathname !== editorPath) void navigate(editorPath);
              }}
            >
              Сохранить
            </button>
          }
          onCancel={blocker.reset}
          onConfirm={() => dispatch({ type: 'clear' })}
        >
          <p>При переходе на другую страницу несохранённые правки будут потеряны.</p>
        </Confirm>
      )}
    </DraftContext.Provider>
  );
}
