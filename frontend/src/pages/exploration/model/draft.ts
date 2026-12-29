import { useContext, useEffect, useLayoutEffect, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  getExplorationDraft,
  updateExplorationDraft,
  type ExplorationDsl,
} from '../../../shared/api';
import { UnsavedResourceContext } from '../../../shared/routes';

function revision(response: Response) {
  const etag = response.headers.get('ETag');
  if (!etag) throw new Error('Не удалось определить ревизию черновика.');
  return etag;
}

// Числа в параметрах и запросах могут быть точнее Number.
function preserveNumber(_key: string, value: unknown, context?: { source?: string }) {
  if (typeof value !== 'number') return value;
  const raw = context?.source;
  if (raw && raw === JSON.stringify(value)) return value;
  if (raw && 'rawJSON' in JSON && typeof JSON.rawJSON === 'function') return JSON.rawJSON(raw);
  if (!raw && Number.isSafeInteger(value)) return value;
  throw new Error('Для точного чтения чисел обновите браузер.');
}

export async function loadDraft(signal: AbortSignal) {
  const { response } = await getExplorationDraft({ signal, parseAs: 'stream' });
  if (!response?.ok) throw new Error('Не удалось загрузить черновик.');
  const doc: ExplorationDsl = JSON.parse(await response.text(), preserveNumber) ?? {
    schema_version: 2,
    tabs: [{ id: 'tab1' }],
  };
  return { doc, etag: revision(response) };
}

export async function saveDraft(doc: ExplorationDsl, etag: string) {
  const { response } = await updateExplorationDraft({ body: doc, headers: { 'If-Match': etag } });
  if (response?.status === 409)
    throw new Error(
      'Черновик изменён в другой вкладке. Скопируйте свои правки перед обновлением страницы.',
    );
  if (!response?.ok) throw new Error('Не удалось сохранить черновик.');
  return revision(response);
}

export function useDraft() {
  const { state } = useSessionState();
  const [, setResource] = useContext(UnsavedResourceContext);
  const [base, setBase] = useState<Awaited<ReturnType<typeof loadDraft>>>();
  const [doc, update] = useState<ExplorationDsl>();
  const [error, setError] = useState<string>();
  const [writing, setWriting] = useState(false);
  const dirty = doc !== base?.doc;
  const active = state.status === 'authenticated';
  useLayoutEffect(() => {
    if (!dirty) return;
    setResource('исследования');
    return () => setResource('');
  }, [dirty, setResource]);

  useEffect(() => {
    if (!active || error || base) return;
    const controller = new AbortController();
    loadDraft(controller.signal).then(
      (result) => {
        if (controller.signal.aborted) return;
        setBase(result);
        update(result.doc);
      },
      (e: Error) => {
        if (!controller.signal.aborted) setError(e.message);
      },
    );
    return () => controller.abort();
  }, [active, error, base]);

  useLayoutEffect(() => {
    if (!active || error || writing || !dirty || !doc || !base) return;
    const timer = setTimeout(() => {
      setWriting(true);
      saveDraft(doc, base.etag)
        .then(
          (etag) => setBase({ doc, etag }),
          (e: Error) => setError(e.message),
        )
        .finally(() => setWriting(false));
    }, 250);
    return () => clearTimeout(timer);
  }, [active, error, writing, dirty, doc, base]);

  return { doc, update, saving: dirty && !error, error, retry: () => setError(undefined) };
}
