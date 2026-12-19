import { useEffect, useLayoutEffect, useReducer, type PropsWithChildren } from 'react';
import { useBlocker } from 'react-router';
import { dirty, DraftContext, reducer } from '../../entities/report-draft';
import { can, useSessionState } from '../../entities/session';
import { routePattern, linkTo } from '../../shared/routes';
import { Confirm } from '../../shared/ui/Confirm';

export function DraftProvider({ children }: PropsWithChildren) {
  const { state } = useSessionState();
  const [stored, dispatch] = useReducer(reducer, null);
  const allowed =
    state.status === 'authenticated' &&
    can(state.me, 'edit_reports') &&
    state.me.id === stored?.owner;
  const draft = allowed ? stored : null;
  const revoked = 'me' in state && !allowed;
  useLayoutEffect(() => {
    if (stored && revoked) dispatch({ type: 'clear' });
  }, [revoked, stored]);
  const unsaved = stored && dirty(stored);
  useEffect(() => {
    if (!unsaved) return;
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
      event.returnValue = true;
    }
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [unsaved]);

  const blocker = useBlocker(({ nextLocation: { pathname } }) => {
    if (!stored || !unsaved || revoked || pathname === '/login') return false;
    const next = routePattern(pathname);
    if (next === '/runs' || next === '/runs/:id') return false;
    return (
      pathname !==
      (stored.base.id ? linkTo('/reports/:id/edit', { id: stored.base.id }) : '/reports/new')
    );
  });
  useEffect(() => {
    if (!stored && blocker.state === 'blocked') blocker.proceed();
  }, [stored, blocker]);
  return (
    <DraftContext.Provider value={{ draft, dispatch }}>
      {children}
      {draft && blocker.state === 'blocked' && (
        <Confirm
          title="Отбросить изменения отчёта?"
          action="Отбросить"
          onCancel={blocker.reset}
          onConfirm={() => dispatch({ type: 'clear' })}
        >
          <p>При переходе на другую страницу несохранённые правки будут потеряны.</p>
        </Confirm>
      )}
    </DraftContext.Provider>
  );
}
