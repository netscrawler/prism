import type { SessionState } from '../entities/session';
import type { Me } from '../shared/api';
import { datasetDraftId, routePattern } from '../shared/routes';
import { isPageModule, type PageModule } from './pageModules';
import { pages, permittedPage } from './Router';

export function isShellPath(path: string): boolean {
  const pattern = routePattern(path);
  return path === '/login' || pages.some((page) => page.path === pattern);
}

export function sessionReturnPath(path: unknown, me: Me): string | undefined {
  if (typeof path === 'string' && permittedPage(path, me)) return path;
}

export function sessionPage(path: string, session: SessionState) {
  if (!isShellPath(path)) return 'not-found';
  switch (session.status) {
    case 'checking':
      return 'checking';
    case 'unavailable':
      return 'unavailable';
    case 'guest':
      return 'login';
    case 'restricted':
      return 'password';
    case 'authenticated': {
      const page = permittedPage(path, session.me);
      if (page?.path === '/exploration') return 'exploration';
      if (page?.path === '/') return 'home';
      if (page?.path === '/reports' || page?.path === '/reports?archived=true') return 'catalog';
      if (page?.path === '/reports/:id/versions' || page?.path === '/reports/:id/versions/:version')
        return 'versions';
      if (page?.path.startsWith('/dashboards')) return 'dashboards';
      if (page?.path.startsWith('/datasets')) return 'datasets';
      if (page?.path.startsWith('/connections')) return 'connections';
      if (page?.path.startsWith('/secrets')) return 'secrets';
      if (page?.path.startsWith('/recipients')) return 'recipients';
      if (page?.path.startsWith('/crons')) return 'crons';
      if (page?.path.startsWith('/alert-rules')) return 'alert-rules';
      if (page?.path.startsWith('/chats')) return 'chats';
      if (page?.path.startsWith('/scripts')) return 'scripts';
      if (page?.path.startsWith('/users')) return 'users';
      if (page?.path.startsWith('/groups')) return 'groups';
      if (page?.path.startsWith('/ldap-mappings')) return 'ldap-mappings';
      if (page?.path === '/integrations') return 'integrations';
      if (page?.path === '/audit') return 'audit';
      if (page?.path === '/system') return 'system';
      if (page?.action === 'reports') return 'report';
      if (page) return page.action;
      return 'redirect';
    }
  }
}

export function pageModules(path: string, session: SessionState): PageModule[] {
  const page = sessionPage(path, session);
  switch (page) {
    case 'redirect':
    case 'not-found':
    case 'checking':
    case 'unavailable':
      return [];
    case 'login':
    case 'password':
      return ['auth'];
    case 'own_runs':
      return [path === '/runs' ? 'runs' : 'run-details'];
    case 'datasets':
      return datasetDraftId(path) || path === '/datasets/new'
        ? ['datasets', 'report-editor']
        : ['datasets'];
    case 'catalog':
      return ['report-catalog'];
    case 'edit_reports':
      return ['report-editor'];
    case 'report_access':
      return ['report-access'];
    case 'versions':
      return ['report-versions'];
    case 'report':
      return ['report-view'];
    case 'ldap-mappings':
      return ['directory'];
    default:
      return isPageModule(page) ? [page] : [];
  }
}
