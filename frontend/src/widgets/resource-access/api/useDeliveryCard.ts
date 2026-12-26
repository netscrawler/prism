import { useQueryClient } from '@tanstack/react-query';
import { useContext, useLayoutEffect, useState } from 'react';
import { isTemporaryReadError, type ObjectActions } from '../../../shared/api';
import { UnsavedResourceContext } from '../../../shared/routes';
import type { Failure } from './access';

export function useDeliveryCard<Item extends { actions: ObjectActions; revision: number }, Draft>(
  label: string,
  detailKey: readonly unknown[],
  detail: { error: Error | null; isFetching: boolean },
  current: Item | undefined,
  allowed: boolean,
  create = false,
) {
  const client = useQueryClient();
  const [, setResource] = useContext(UnsavedResourceContext);
  const [draft, setDraft] = useState<Draft>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState<Item>();
  const [confirm, setConfirm] = useState(false);
  const [checking, setChecking] = useState(false);
  const item =
    saved &&
    (!current || saved.revision > current.revision) &&
    (detail.isFetching || (detail.error && isTemporaryReadError(detail.error)))
      ? saved
      : current;
  const writable = allowed && (create || !!item?.actions?.edit);
  const readOnlyReason = allowed
    ? 'Только просмотр. Нет права изменения объекта.'
    : 'Только просмотр. Для изменений нужно право управления рассылками.';
  const manage = allowed && !!item?.actions?.manage;

  useLayoutEffect(() => {
    setResource(draft ? label : '');
    return () => setResource('');
  }, [draft, label, setResource]);
  function clear() {
    setDraft(undefined);
    setSaved(undefined);
    setFailure(undefined);
    setChecking(false);
  }
  useLayoutEffect(() => {
    if (!manage) setConfirm(false);
    if ((current && !current.actions.edit) || (detail.error && !isTemporaryReadError(detail.error)))
      clear();
  }, [manage, current, detail.error]);
  function resetDetail() {
    clear();
    void client.resetQueries({ queryKey: detailKey });
  }
  function deniedWrite(problem: Failure) {
    if (
      create ||
      !(problem.status === 404 || (problem.status === 403 && problem.error !== 'csrf_failed'))
    )
      return false;
    resetDetail();
    return true;
  }
  return {
    item,
    writable,
    readOnlyReason,
    manage,
    resetDetail,
    deniedWrite,
    draft,
    setDraft,
    failure,
    setFailure,
    saved,
    setSaved,
    checking,
    setChecking,
    confirm,
    setConfirm,
  };
}
