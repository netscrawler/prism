const imports = {
  auth: () => import('../pages/auth'),
  profile: () => import('../pages/profile'),
  home: () => import('../pages/home'),
  'report-catalog': () => import('../pages/report-catalog'),
  'report-editor': () => import('../pages/report-editor'),
  dashboards: () => import('../pages/dashboards'),
  exploration: () => import('../pages/exploration'),
  datasets: () => import('../pages/datasets'),
  'report-view': () => import('../pages/report-view'),
  'report-access': () => import('../pages/report-access'),
  'report-versions': () => import('../pages/report-versions'),
  connections: () => import('../pages/connections'),
  secrets: () => import('../pages/secrets'),
  recipients: () => import('../pages/recipients'),
  'alert-rules': () => import('../pages/alert-rules'),
  integrations: () => import('../pages/integrations'),
  audit: () => import('../pages/audit'),
  system: () => import('../pages/system'),
  users: () => import('../pages/users'),
  directory: () => import('../pages/directory'),
  groups: () => import('../pages/groups'),
  crons: () => import('../pages/crons'),
  chats: () => import('../pages/chats'),
  scripts: () => import('../pages/scripts'),
  runs: () => import('../pages/runs'),
  'run-details': () => import('../pages/run-details'),
};
export type PageModule = keyof typeof imports;
export function isPageModule(name: string): name is PageModule {
  return Object.hasOwn(imports, name);
}

function pageAssets(name: PageModule) {
  return (
    document
      .querySelector<HTMLMetaElement>('meta[name="page-' + name + '"]')
      ?.content.split(' ') ?? ['/src/pages/' + name + '/index.ts']
  );
}

const loaded = new Map<PageModule, unknown>();
const failed = new Set<PageModule>();
let attempt = 0;

export function retryURL(file: string, number: number) {
  return file.startsWith('/assets/')
    ? file.replace('/assets/', '/assets/retry-' + number + '/')
    : file + '?retry=' + number;
}

export async function loadPage<T extends PageModule>(name: T) {
  type Module = Awaited<ReturnType<(typeof imports)[T]>>;
  if (loaded.has(name)) return loaded.get(name) as Module;

  try {
    let result;
    if (!failed.has(name)) result = await imports[name]();
    else {
      // Chromium запоминает отклонённый import() по адресу до перезагрузки.
      const files = pageAssets(name);
      await Promise.all(files.filter((file) => file.endsWith('.css')).map(restoreStyles));
      const file = retryURL(files[0]!, ++attempt);
      const chunk = await import(/* @vite-ignore */ file);
      // В общем чанке Rollup может вернуть пространство имён страницы отдельным экспортом.
      result =
        Object.values(chunk).find(
          (value) => Object.prototype.toString.call(value) === '[object Module]',
        ) ?? chunk;
    }
    loaded.set(name, result);
    return result as Module;
  } catch (error) {
    failed.add(name);
    throw error;
  }
}

function restoreStyles(file: string) {
  const link = document.querySelector<HTMLLinkElement>(
    'link[rel="stylesheet"][href="' + file + '"]',
  );
  try {
    if (link?.sheet?.cssRules) return;
  } catch {
    // Chromium оставляет у оборванного запроса недоступную таблицу стилей.
  }
  link?.remove();
  return new Promise<void>((resolve, reject) => {
    const sheet = document.createElement('link');
    sheet.rel = 'stylesheet';
    sheet.href = file;
    sheet.onload = () => resolve();
    sheet.onerror = reject;
    document.head.append(sheet);
  });
}
