export type TabStatus = 'clean' | 'other' | 'unknown';

async function lockName(csrf: string) {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(csrf));
  return 'prism-dirty-' + btoa(String.fromCharCode(...new Uint8Array(digest)));
}

const pendingChannel = 'prism-dirty-pending';

// Браузер снимает отметку и при аварийном закрытии вкладки.
export function markUnsaved(csrf: string) {
  let release!: () => void;
  const held = new Promise<void>((resolve) => (release = resolve));
  // Пока браузер не зарегистрировал отметку, отвечаем на прямой запрос.
  const pending =
    typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(pendingChannel);
  let session = 'unknown';
  if (pending)
    pending.onmessage = ({ data }) => {
      if (data === 'check') pending.postMessage(session);
    };
  void lockName(csrf)
    .then((name) => {
      session = name;
      return navigator.locks.request(name, { mode: 'shared' }, () => {
        pending?.close();
        return held;
      });
    })
    .catch(() => undefined);
  return () => {
    pending?.close();
    release();
  };
}

async function otherTabs(csrf: string, local: boolean): Promise<TabStatus> {
  try {
    const name = await lockName(csrf);
    const probe = new BroadcastChannel(pendingChannel);
    let pending = false;
    probe.onmessage = ({ data }) => {
      if (data === name || data === 'unknown') pending = true;
    };
    probe.postMessage('check');
    await new Promise((resolve) => setTimeout(resolve, 120));
    probe.close();
    if (pending) return 'unknown';
    const { held } = await navigator.locks.query();
    if (held)
      return held.filter((lock) => lock.name === name).length > Number(local) ? 'other' : 'clean';
  } catch {
    // Без доступа к Web Locks решение о выходе остаётся за пользователем.
  }
  return 'unknown';
}

export function checkTabs(csrf: string, local: boolean, done: (status: TabStatus) => void) {
  let active = true;
  void otherTabs(csrf, local).then((status) => {
    if (active) done(status);
  });
  return () => {
    active = false;
  };
}
