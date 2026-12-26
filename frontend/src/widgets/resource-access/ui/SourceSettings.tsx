import { ArrowLeft } from 'lucide-react';
import { ActionBar } from '../../../shared/ui/ActionBar';
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useContext, useLayoutEffect, useState, type ReactNode } from 'react';
import { useSessionState } from '../../../entities/session';
import { UnsavedResourceContext } from '../../../shared/routes';
import type { Connection, SecretMetadata } from '../../../shared/api';
import { ResourceAccess } from './ResourceAccess';

export function SourceSettings({
  resource,
  item,
  busy,
  onReset,
  back,
  heading,
  children,
}: {
  resource: 'connection' | 'secret';
  item: Connection | SecretMetadata | undefined;
  busy: boolean;
  onReset: () => void;
  back: () => void;
  heading: ReactNode;
  children: ReactNode;
}) {
  const { state } = useSessionState();
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const [dirty, setDirty] = useContext(UnsavedResourceContext);
  const onDirty = useCallback((value: boolean) => setDirty(value ? 'доступа' : ''), [setDirty]);
  const [saved, setSaved] = useState(false);
  const manage = item?.actions.manage;
  useLayoutEffect(() => {
    if (!manage) setOpen(false);
  }, [manage]);
  function close(success: boolean) {
    setOpen(false);
    setSaved(success);
    onReset();
    for (const key of [
      resource + 's',
      'graph-contracts',
      'connection-dictionaries',
      'http-references',
    ])
      void client.invalidateQueries({ queryKey: [key] });
  }
  return (
    <>
      <ActionBar>
        <button onClick={back}>
          <ArrowLeft size={15} aria-hidden />
          {resource === 'secret' ? 'К секретам' : 'К списку подключений'}
        </button>
        {manage && (
          <button
            aria-expanded={open}
            disabled={busy || !!dirty}
            onClick={() => {
              setOpen(!open);
              setSaved(false);
            }}
          >
            Доступ
          </button>
        )}
      </ActionBar>
      {heading}
      {saved && <p role="status">Доступ сохранён.</p>}
      {open && manage && item ? (
        <ResourceAccess
          resource={resource}
          name={item.name}
          id={item.id}
          active={state.status === 'authenticated'}
          onDirty={onDirty}
          onUnavailable={() => close(false)}
          onClose={close}
        />
      ) : (
        children
      )}
    </>
  );
}
