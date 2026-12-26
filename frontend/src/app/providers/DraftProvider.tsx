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
import {
  dirty,
  DraftContext,
  reducer,
  type EditorView,
  type LayoutSelection,
} from '../../entities/report-draft';
import { can, useSessionState } from '../../entities/session';
import { isReportPath, routePattern, linkTo, UnsavedResourceContext } from '../../shared/routes';
import { LeaveConfirm } from '../../shared/ui/Confirm';

const initialLayout: LayoutSelection = { output: '' };

export function DraftProvider({ children }: PropsWithChildren) {
  const { state, version } = useSessionState();
  const client = useQueryClient();
  const navigate = useNavigate();
  const { pathname, state: location } = useLocation();
  const [saveRequest, requestSave] = useState(0);
  const [stored, dispatch] = useReducer(reducer, null);
  useLayoutEffect(() => {
    if (!stored?.base) client.removeQueries({ queryKey: ['draft-test'] });
  }, [client, stored?.base]);
  const [view, setView] = useState<EditorView>('properties');
  const [selectedNode, selectNode] = useState('');
  const [layoutSelection, selectLayout] = useState(initialLayout);
  useLayoutEffect(() => {
    setView('properties');
    selectNode('');
    selectLayout(initialLayout);
  }, [stored?.owner, stored?.base.id]);
  const [comment, setComment] = useState('');
  useLayoutEffect(() => setComment(''), [stored?.owner, stored?.base.id, stored?.base.version]);
  const allowed =
    state.status === 'authenticated' &&
    can(state.me, 'edit_reports') &&
    state.me.id === stored?.owner;
  const draft = allowed ? stored : null;
  const current = useRef({ draft, version, resourceDirty: '' });
  const editorPath = draft?.base.id
    ? linkTo('/reports/:id/edit', { id: draft.base.id })
    : '/reports/new';
  const revoked = 'me' in state && !allowed;
  useLayoutEffect(() => {
    if (stored && revoked) dispatch({ type: 'clear' });
  }, [revoked, stored]);
  const resourceState = useState('');
  const [resourceDirty] = resourceState;
  const openingSave = useRef(false);
  const reportDirty = stored && dirty(stored);
  const unsaved = resourceDirty || reportDirty;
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
    if (isReportPath(pathname)) return true;
    const next = routePattern(pathname);
    if (next !== '/reports/new' && next !== '/reports/:id/edit') return false;
    return pathname !== (id ? linkTo('/reports/:id/edit', { id }) : '/reports/new');
  }
  const blocker = useBlocker(({ nextLocation, historyAction }) => {
    if (nextLocation.pathname === '/login' || openingSave.current) return false;
    const created =
      historyAction === 'REPLACE' &&
      (pathname === '/scripts/new' ||
        pathname === '/crons/new' ||
        pathname === '/alert-rules/new' ||
        pathname === '/users/new' ||
        pathname === '/groups/new' ||
        pathname === '/ldap-mappings/new' ||
        pathname === '/connections/new' ||
        pathname === '/secrets/new' ||
        pathname === '/recipients/new') &&
      nextLocation.state?.created;
    return (
      (!!current.current.resourceDirty && !created) ||
      leavesReport(nextLocation.pathname, current.current.draft?.base.id)
    );
  });
  const accessDirty = resourceDirty && routePattern(pathname) === '/reports/:id/access';
  const askReport = blocker.state === 'blocked' && leavesReport(blocker.location.pathname);
  useLayoutEffect(() => {
    if (
      blocker.state === 'blocked' &&
      (current.current.version !== version || (!resourceDirty && !askReport))
    )
      blocker.reset();
    current.current = { draft, version, resourceDirty };
    if (!draft && state.status !== 'checking') requestSave(0);
  }, [blocker, resourceDirty, askReport, draft, version, state.status]);
  return (
    <DraftContext.Provider
      value={{
        draft,
        dispatch,
        view,
        setView,
        selectedNode,
        selectNode,
        layoutSelection,
        selectLayout,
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
            void navigate(linkTo('/reports/:id/edit', { id: base.id }), {
              replace: true,
              state: { fromCatalog: location?.fromCatalog },
            });
          }
        },
      }}
    >
      <UnsavedResourceContext.Provider value={resourceState}>
        {children}
      </UnsavedResourceContext.Provider>
      {blocker.state === 'blocked' && (resourceDirty || (askReport && draft)) && (
        <LeaveConfirm
          resourceWithReport={askReport ? resourceDirty : undefined}
          secondary={
            accessDirty ? (
              <button type="submit" form="report-access" onClick={blocker.reset}>
                Сохранить доступ
              </button>
            ) : (
              askReport &&
              draft && (
                <button
                  type="button"
                  onClick={() => {
                    blocker.reset();
                    requestSave(1);
                    if (pathname !== editorPath) {
                      openingSave.current = true;
                      void navigate(editorPath);
                      openingSave.current = false;
                    }
                  }}
                >
                  {resourceDirty
                    ? 'Уйти без сохранения ' + resourceDirty + ' и перейти к сохранению отчёта'
                    : 'Сохранить'}
                </button>
              )
            )
          }
          onCancel={blocker.reset}
          onConfirm={() => {
            if (accessDirty) client.removeQueries({ queryKey: ['access-choice', version] });
            if (askReport) dispatch({ type: 'clear' });
            blocker.proceed();
          }}
        />
      )}
    </DraftContext.Provider>
  );
}
