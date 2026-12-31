import { discardConnectionDraft } from '../../shared/api';
import { useQueryClient } from '@tanstack/react-query';
import {
  useState,
  useCallback,
  useRef,
  useEffect,
  useLayoutEffect,
  useReducer,
  type PropsWithChildren,
} from 'react';
import { useBlocker, useNavigate, useLocation } from 'react-router';
import {
  dirty,
  saveMessage,
  type SaveOutcome,
  type Action,
  DraftContext,
  reducer,
  type EditorView,
  type LayoutSelection,
} from '../../entities/report-draft';
import { can, useSessionState } from '../../entities/session';
import {
  datasetDraftId,
  isReportPath,
  routePattern,
  linkTo,
  UnsavedResourceContext,
} from '../../shared/routes';
import { markUnsaved } from '../unsavedTabs';
import { loadPage } from '../pageModules';
import { pageModules } from '../sessionRoutes';
import { Confirm, LeaveConfirm } from '../../shared/ui/Confirm';

type Temporary = { id: string; report?: string; owner: string };
const initialLayout: LayoutSelection = { output: '' };

export function DraftProvider({ children }: PropsWithChildren) {
  const { state, version } = useSessionState();
  const client = useQueryClient();
  const navigate = useNavigate();
  const { pathname, search, key, state: location } = useLocation();
  const [saveRequest, requestSave] = useState(0);
  const [outcome, recordWrite] = useState<SaveOutcome>();
  const [stored, update] = useReducer(reducer, null);
  const dispatch = useCallback((action: Action) => {
    if (action.type === 'open' || action.type === 'clear') recordWrite(undefined);
    update(action);
  }, []);
  useLayoutEffect(() => {
    if (!stored?.base) client.removeQueries({ queryKey: ['draft-test'] });
  }, [client, stored?.base]);
  const previousDraft = useRef<Temporary>(undefined);
  const [unconfirmed, setUnconfirmed] = useState<Temporary>();
  async function removeTemporary(previous: Temporary) {
    setUnconfirmed(undefined);
    const result = await discardConnectionDraft({
      headers: {
        'X-Report-Draft': previous.id,
        ...(previous.report ? { 'X-Report-ID': previous.report } : {}),
      },
    });
    if (!result.response?.ok) setUnconfirmed(previous);
  }
  async function discardConnections() {
    const previous = previousDraft.current;
    previousDraft.current = undefined;
    if (previous) await removeTemporary(previous);
  }
  useEffect(() => {
    if (previousDraft.current?.id !== stored?.connectionDraft) {
      void discardConnections();
      if (stored?.connectionDraft)
        previousDraft.current = {
          id: stored.connectionDraft,
          report: stored.base.id,
          owner: stored.owner,
        };
    }
  }, [stored?.connectionDraft, stored?.base.id, stored?.owner]);
  const opened = useRef(new Set<string>());
  const [view, setView] = useState<EditorView>('properties');
  const [selectedNode, selectNode] = useState('');
  const [layoutSelection, selectLayout] = useState(initialLayout);
  useLayoutEffect(() => {
    opened.current.clear();
    setView('properties');
    selectNode('');
    selectLayout(initialLayout);
  }, [stored?.owner, stored?.base.id]);
  useLayoutEffect(() => {
    const id = stored?.base.id;
    if (opened.current.has(key) || !id || pathname !== linkTo('/reports/:id/edit', { id })) return;
    const params = new URLSearchParams(search);
    const view = params.get('view');
    if (view !== 'json' && view !== 'graph') return;
    opened.current.add(key);
    setView(view);
    if (view === 'graph') selectNode(params.get('node_id') ?? '');
  }, [key, pathname, search, stored?.owner, stored?.base.id]);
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
  const sameOwner = state.status === 'authenticated' && stored?.owner === state.me.id;
  // При 403 перепроверка сессии может размонтировать редактор раньше обработчика записи.
  const refused =
    state.failure?.method === (stored?.base.id ? 'PUT' : 'POST') &&
    state.failure.path === '/api/v1/reports' + (stored?.base.id ? '/' + stored.base.id : '');
  useLayoutEffect(() => {
    if (stored && revoked) dispatch({ type: 'clear' });
  }, [revoked, stored]);
  const resourceState = useState('');
  const [resourceDirty] = resourceState;
  const openingSave = useRef(false);
  const reportDirty = stored && dirty(stored);
  const unsaved = !!(resourceDirty || reportDirty);
  // При перепроверке той же сессии форма скрыта, но правки остаются.
  useLayoutEffect(() => {
    if (unsaved && 'me' in state && state.me.csrf_token) return markUnsaved(state.me.csrf_token);
  }, [unsaved, version]);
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
  function missingModules(next: string) {
    if (state.status !== 'authenticated') return [];
    const source = pageModules(pathname, state);
    if (!source.length) return [];
    return pageModules(next, state).filter((name) => !source.includes(name));
  }
  const blocker = useBlocker(({ nextLocation, historyAction }) => {
    if (nextLocation.pathname === '/login' || openingSave.current) return false;
    const editing = datasetDraftId(pathname);
    if (editing && editing === datasetDraftId(nextLocation.pathname)) return false;
    const created =
      historyAction === 'REPLACE' &&
      (pathname === '/datasets/new' ||
        (pathname === '/exploration' &&
          !new URLSearchParams(search).has('id') &&
          nextLocation.state?.draftKey === key) ||
        pathname === '/scripts/new' ||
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
      missingModules(nextLocation.pathname).length > 0 ||
      (!!current.current.resourceDirty && !created) ||
      leavesReport(nextLocation.pathname, current.current.draft?.base.id)
    );
  });
  const accessDirty = resourceDirty && routePattern(pathname) === '/reports/:id/access';
  const askReport = blocker.state === 'blocked' && leavesReport(blocker.location.pathname);
  const target = blocker.location;
  const [result, setResult] = useState<{ target: typeof target; failed: boolean }>();
  const settled = target && result?.target === target;
  const ready = settled && !result.failed && state.status === 'authenticated';
  useEffect(() => {
    if (settled || !target || blocker.state !== 'blocked' || state.status !== 'authenticated')
      return;
    let active = true;
    Promise.all(missingModules(target.pathname).map(loadPage)).then(
      () => {
        if (active) setResult({ target, failed: false });
      },
      () => {
        if (active) setResult({ target, failed: true });
      },
    );
    return () => {
      active = false;
    };
  }, [target, blocker.state, settled, state, pathname]);
  useLayoutEffect(() => {
    if (blocker.state === 'blocked') {
      if (
        current.current.version !== version ||
        state.status === 'guest' ||
        state.status === 'restricted'
      )
        blocker.reset();
      else if (ready && !resourceDirty && !askReport) blocker.proceed();
    }
    if (!target && result) setResult(undefined);
    current.current = { draft, version, resourceDirty };
    if (!draft && state.status !== 'checking') requestSave(0);
  }, [blocker, target, result, ready, resourceDirty, askReport, draft, version, state.status]);
  return (
    <DraftContext.Provider
      value={{
        draft,
        dispatch,
        discardConnections,
        view,
        setView,
        selectedNode,
        selectNode,
        layoutSelection,
        selectLayout,
        comment,
        setComment,
        saveRequest,
        recordWrite,
        lostAccess: sameOwner && revoked,
        saveMessage: sameOwner ? saveMessage(refused ? 'rejected' : outcome, !!reportDirty) : '',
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
          previousDraft.current = undefined;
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
      {unconfirmed && state.status === 'authenticated' && unconfirmed.owner === state.me.id && (
        <Confirm
          title="Удаление временных подключений не подтверждено"
          action="Повторить удаление"
          cancel="Закрыть"
          onCancel={() => setUnconfirmed(undefined)}
          onConfirm={() => void removeTemporary(unconfirmed)}
        >
          <p>
            Если временные подключения остались на сервере, они удалятся после 24 часов бездействия.
          </p>
        </Confirm>
      )}
      {blocker.state === 'blocked' &&
        settled &&
        result.failed &&
        state.status === 'authenticated' && (
          <Confirm
            title="Не удалось открыть раздел"
            action="Обновить страницу"
            onCancel={blocker.reset}
            onConfirm={() => window.location.reload()}
            secondary={
              <button type="button" onClick={() => setResult(undefined)}>
                Повторить переход
              </button>
            }
          >
            <p>
              Проверьте соединение и повторите переход. При обновлении страницы несохранённые
              изменения пропадут. Чтобы сохранить их, отмените переход.
            </p>
          </Confirm>
        )}
      {blocker.state === 'blocked' && ready && (resourceDirty || (askReport && draft)) && (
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
