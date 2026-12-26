import { ArrowLeft } from 'lucide-react';
import { ActionBar } from '../../../shared/ui/ActionBar';
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useContext, useLayoutEffect, useState, type ReactNode } from 'react';
import { useSessionState } from '../../../entities/session';
import { UnsavedResourceContext } from '../../../shared/routes';
import type { ObjectActions } from '../../../shared/api';
import { ResourceAccess } from './ResourceAccess';

const backLabels = {
  connection: 'К списку подключений',
  secret: 'К секретам',
  recipient: 'К получателям',
  cron: 'К расписаниям',
  chat: 'К чатам',
  'alert-rule': 'К правилам',
};

export function SourceSettings({
  resource,
  item,
  busy,
  onReset,
  back,
  backDisabled,
  allowManage = true,
  heading,
  children,
}: {
  resource: keyof typeof backLabels;
  item: { id: string; actions: ObjectActions; name?: string; title?: string | null } | undefined;
  busy: boolean;
  onReset: () => void;
  back: () => void;
  backDisabled?: boolean;
  allowManage?: boolean;
  heading: ReactNode;
  children: ReactNode;
}) {
  const { state } = useSessionState();
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const [dirty, setDirty] = useContext(UnsavedResourceContext);
  const onDirty = useCallback((value: boolean) => setDirty(value ? 'доступа' : ''), [setDirty]);
  const [saved, setSaved] = useState(false);
  // Пока профиль перепроверяется, карточка скрыта. Сохраняем ввод до ответа.
  const manage = item?.actions?.manage && (allowManage || state.status === 'checking');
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
        <button onClick={back} disabled={backDisabled}>
          <ArrowLeft size={15} aria-hidden />
          {backLabels[resource]}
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
          name={item.name ?? (item.title || 'Чат')}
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
