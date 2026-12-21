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
import { Confirm } from '../../shared/ui/Confirm';

const initialLayout: LayoutSelection = { output: '' };

export function DraftProvider({ children }: PropsWithChildren) {
  const { state, version } = useSessionState();
  const client = useQueryClient();
  const navigate = useNavigate();
  const { pathname } = useLocation();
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
  const current = useRef({ draft, version });
  useLayoutEffect(() => {
    current.current = { draft, version };
    if (!draft && state.status !== 'checking') requestSave(0);
  }, [draft, version, state.status]);
  const editorPath = draft?.base.id
    ? linkTo('/reports/:id/edit', { id: draft.base.id })
    : '/reports/new';
  const revoked = 'me' in state && !allowed;
  useLayoutEffect(() => {
    if (stored && revoked) dispatch({ type: 'clear' });
  }, [revoked, stored]);
  const resourceState = useState('');
  const [resourceDirty] = resourceState;
  const [discardResource, setDiscardResource] = useState(false);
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
  const askResource = !!resourceDirty && !discardResource;
  const blocker = useBlocker(({ nextLocation, historyAction }) => {
    if (nextLocation.pathname === '/login') return false;
    const created =
      historyAction === 'REPLACE' &&
      (pathname === '/scripts/new' ||
        pathname === '/crons/new' ||
        pathname === '/alert-rules/new' ||
        pathname === '/users/new' ||
        pathname === '/groups/new' ||
        pathname === '/ldap-mappings/new' ||
        pathname === '/chats/new' ||
        pathname === '/recipients/new') &&
      nextLocation.state?.created;
    return (
      (askResource && !created) ||
      leavesReport(nextLocation.pathname, current.current.draft?.base.id)
    );
  });
  const askReport = blocker.state === 'blocked' && leavesReport(blocker.location.pathname);
  useEffect(() => {
    if (blocker.state !== 'blocked') setDiscardResource(false);
    else if (!askResource && !askReport) blocker.proceed();
  }, [blocker, askResource, askReport]);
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
            void navigate(linkTo('/reports/:id/edit', { id: base.id }), { replace: true });
          }
        },
      }}
    >
      <UnsavedResourceContext.Provider value={resourceState}>
        {children}
      </UnsavedResourceContext.Provider>
      {askResource && blocker.state === 'blocked' && (
        <Confirm
          title={'Отбросить изменения ' + resourceDirty + '?'}
          action="Отбросить"
          onConfirm={() => setDiscardResource(true)}
          onCancel={blocker.reset}
        >
          При переходе несохранённые изменения {resourceDirty} будут потеряны.
        </Confirm>
      )}
      {!askResource && askReport && draft && blocker.state === 'blocked' && (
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
          onCancel={() => {
            blocker.reset();
            setDiscardResource(false);
          }}
          onConfirm={() => dispatch({ type: 'clear' })}
        >
          <p>Если продолжить, несохранённые правки отчёта будут потеряны.</p>
        </Confirm>
      )}
    </DraftContext.Provider>
  );
}
