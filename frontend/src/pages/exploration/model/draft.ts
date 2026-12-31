import { useContext, useEffect, useLayoutEffect, useMemo, useState } from 'react';
import { hashKey } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import {
  createExploration,
  updateExploration,
  getExplorationDraft,
  getExploration,
  getExplorationVersion,
  readError,
  type ExplorationDocument,
  updateExplorationDraft,
  type ExplorationDsl,
} from '../../../shared/api';
import { UnsavedResourceContext } from '../../../shared/routes';
import { preserveNumber } from './numbers';

function revision(response: Response) {
  const etag = response.headers.get('ETag');
  if (!etag) throw new Error('Не удалось определить ревизию документа.');
  return etag;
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

type Base = { doc: ExplorationDsl; etag: string; saved?: ExplorationDocument };

async function load(
  id: string | null,
  version: number | undefined,
  signal: AbortSignal,
): Promise<Base> {
  if (id === null) return loadDraft(signal);
  const options = { signal, parseAs: 'stream' as const };
  const result =
    version === undefined
      ? await getExploration({ ...options, path: { exploration_id: id } })
      : await getExplorationVersion({ ...options, path: { exploration_id: id, version } });
  if (!result.response?.ok) throw readError(result);
  return namedBase(result.response, version !== undefined);
}

async function namedBase(response: Response, historical = false) {
  const saved: ExplorationDocument = JSON.parse(await response.text(), preserveNumber);
  return { saved, doc: saved.document, etag: historical ? '' : revision(response) };
}

async function saveNamed(base: Base, doc: ExplorationDsl) {
  const { saved, etag } = base;
  const body = { ...doc, name: doc.name! };
  const result = saved
    ? await updateExploration({
        path: { exploration_id: saved.id },
        body,
        headers: { 'If-Match': etag },
        parseAs: 'stream',
      })
    : await createExploration({ body, parseAs: 'stream' });
  if (result.response?.status === 409)
    throw new Error(
      'Исследование изменено. Ваши правки остались на странице. Сравните их с текущей версией в другой вкладке.',
    );
  if (!result.response?.ok) throw readError(result);
  return namedBase(result.response);
}

export function useWorkspace(id: string | null, version?: number) {
  const { state } = useSessionState();
  const [, setResource] = useContext(UnsavedResourceContext);
  const [base, setBase] = useState<Base>();
  const [doc, update] = useState<ExplorationDsl>();
  const [error, setError] = useState<string>();
  const [writing, setWriting] = useState(false);
  const dirty = useMemo(
    () => doc !== base?.doc && (!base?.saved || hashKey([doc]) !== hashKey([base.doc])),
    [doc, base],
  );
  const editable =
    version === undefined && (base?.saved?.level === 'edit' || base?.saved?.level === 'manage');
  const [formDirty, setFormDirty] = useState(false);
  const protect = formDirty || (dirty && (id === null || editable));
  const active = state.status === 'authenticated';
  useLayoutEffect(() => {
    if (!protect) return;
    setResource('исследования');
    return () => setResource('');
  }, [protect, setResource]);

  useEffect(() => {
    if (!active || error || base) return;
    const controller = new AbortController();
    load(id, version, controller.signal).then(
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
  }, [active, error, base, id, version]);

  useLayoutEffect(() => {
    if (id !== null || !active || error || writing || !dirty || !doc || !base || base.saved) return;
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
  }, [id, active, error, writing, dirty, doc, base]);

  const [panel, setPanel] = useState('');
  if (base?.saved && panel === 'Сохранить как…') setPanel(dirty ? 'Описание и заметки' : '');

  async function save(current: Base, submitted: ExplorationDsl) {
    // Пока создаётся версия 1, поздний ввод не должен запускать запись старого черновика.
    setWriting(true);
    try {
      const next = await saveNamed(current, submitted);
      setBase(next);
      update((previous) => (previous === submitted ? next.doc : previous));
      return next.saved.version;
    } finally {
      setWriting(false);
    }
  }

  function accessChanged(etag: string, account: string) {
    if (base?.saved?.owner_id === account) return setBase({ ...base, etag });
    // Управляющий мог снять собственное назначение. Заново проверяем доступ к документу.
    setPanel('');
    setBase(undefined);
    update(undefined);
  }

  return {
    panel,
    setPanel,
    accessChanged,
    doc,
    update,
    base,
    save,
    formDirty,
    setFormDirty,
    editable,
    dirty,
    saving: writing || (id === null && !base?.saved && dirty && !error),
    error,
    retry: () => setError(undefined),
  };
}
