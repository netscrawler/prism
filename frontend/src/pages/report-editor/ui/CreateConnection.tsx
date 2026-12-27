import { useQueryClient } from '@tanstack/react-query';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { reportHeaders, useDraft } from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import {
  checkConnection,
  CheckResult,
  ConnectionForm,
  writeConnection,
  type Failure,
} from '../../../features/connection-form';
import type {
  Connection,
  ConnectionInputWritable,
  ConnectionCheckResult,
  EditorDictionaries,
} from '../../../shared/api';
import { UnsavedResourceContext } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import styles from '../../../shared/ui/ReportReview.module.css';
import { ResourceAccess } from '../../../widgets/resource-access';

type Props = {
  dictionaries: EditorDictionaries;
  onOpen: (open: boolean) => void;
  onClose: () => void;
  onAdd: (kind: string, name: string) => void;
};

export function CreateConnection({ dictionaries, onOpen, onClose, onAdd }: Props) {
  const { draft, dispatch } = useDraft();
  const { state } = useSessionState();
  const client = useQueryClient();
  const dialog = useRef<HTMLDialogElement>(null);
  const [id] = useState(() => draft?.connectionDraft ?? crypto.randomUUID());
  const [local, setLocal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure>();
  const [checked, setChecked] = useState<ConnectionCheckResult>();
  const [personal, setPersonal] = useState<Connection>();
  const [accessDirty, setAccessDirty] = useState(false);
  const [dirty] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    onOpen(true);
    return () => {
      onOpen(false);
      element.close();
    };
  }, [onOpen]);
  function clear() {
    setFailure(undefined);
    setChecked(undefined);
  }
  function close() {
    if (!busy && (!(dirty || accessDirty) || window.confirm('Закрыть без сохранения изменений?')))
      onClose();
  }
  async function submit(body: ConnectionInputWritable, test: boolean) {
    if (busy || !draft) return;
    const headers = local ? reportHeaders(draft.base.id, id) : undefined;
    setBusy(true);
    try {
      if (test) {
        setChecked(await checkConnection(body, headers));
        return;
      }
      const result = await writeConnection(body, undefined, headers);
      for (const key of [
        'graph-contracts',
        'connections',
        'connection-dictionaries',
        'secrets',
        'http-references',
      ])
        void client.invalidateQueries({ queryKey: [key] });
      if (!dialog.current) return;
      if (local) {
        dispatch({ type: 'connectionDraft', id });
        onAdd(result.kind, '@report:' + result.id);
      } else setPersonal(result);
    } catch (error) {
      setFailure(error as Failure);
    } finally {
      setBusy(false);
    }
  }
  return (
    <dialog
      ref={dialog}
      className={styles.save}
      aria-labelledby="create-connection"
      onCancel={(event) => {
        event.preventDefault();
        close();
      }}
    >
      <h3 id="create-connection">
        {personal ? 'Доступ к подключению «' + personal.name + '»' : 'Создать подключение'}
      </h3>
      <div className={styles.review}>
        {personal ? (
          <>
            <p role="status">
              Личное подключение создано. Его можно добавить сразу или сначала настроить доступ.
            </p>
            <ResourceAccess
              resource="connection"
              id={personal.id}
              name={personal.name}
              active={state.status === 'authenticated'}
              onDirty={setAccessDirty}
              onUnavailable={onClose}
              onClose={(saved) => {
                void client.invalidateQueries({ queryKey: ['graph-contracts'] });
                if (saved) onAdd(personal.kind, personal.name);
                else onClose();
              }}
            />
          </>
        ) : (
          <>
            <label>
              Область подключения
              <select
                value={local ? 'report' : 'personal'}
                disabled={busy}
                onChange={(event) => {
                  if (
                    dirty &&
                    !window.confirm('Смена области очистит введённые настройки. Продолжить?')
                  )
                    return;
                  clear();
                  setLocal(event.target.value === 'report');
                }}
              >
                <option value="personal">Личное</option>
                <option value="report">Только этот отчёт</option>
              </select>
            </label>
            <p>
              {local
                ? 'Сохраните отчёт, чтобы закрепить подключение. При сбросе правок или после 24 часов бездействия временные настройки удалятся.'
                : 'Можно использовать в нескольких отчётах. После создания вы сможете настроить доступ.'}
            </p>
            {failure && <CommandError failure={failure} />}
            {checked && <CheckResult result={checked} source="Введённые настройки" />}
            <ConnectionForm
              key={String(local)}
              reportOnly={local}
              dictionaries={dictionaries}
              busy={busy}
              fields={failure?.fields ?? []}
              savedCheck={0}
              onAttempt={clear}
              onChange={(fields) => {
                setChecked(undefined);
                if (failure) setFailure(fields.length ? { ...failure, fields } : undefined);
              }}
              onSubmit={(body, test) => void submit(body, test)}
            />
          </>
        )}
      </div>
      <div className={styles.actions}>
        <button disabled={busy} onClick={close}>
          Закрыть
        </button>
        {personal && (
          <button
            className={styles.primary}
            disabled={accessDirty}
            onClick={() => onAdd(personal.kind, personal.name)}
          >
            Добавить в схему
          </button>
        )}
      </div>
    </dialog>
  );
}
