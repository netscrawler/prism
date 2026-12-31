import { unchangedIssues } from './reportIssues';
import { useLayoutEffect, useRef, useState } from 'react';
import {
  atPointer,
  inspect,
  luaOutputConflict,
  parseSource,
  useDraft,
  type Draft,
} from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import { validate } from '../api/validate';
import { write } from '../api/write';
import { checkCreatedName } from '../../../entities/report';
import { apiError } from '../../../shared/api';

type CheckResult = {
  snapshot: Draft;
  late: boolean;
  failure: Pick<ReturnType<typeof apiError>, 'message' | 'fields' | 'truncated'> | null;
};

function remainingErrors(result: CheckResult, draft: Draft) {
  const { snapshot, failure } = result;
  if (!failure?.fields.length || snapshot.base !== draft.base) return;
  const fields = unchangedIssues(snapshot.text, draft.text, failure.fields);
  if (fields.length) return { snapshot: draft, failure: { ...failure, fields }, late: false };
}

export function useSave(draft: Draft | null, version: number) {
  const { clearFailure } = useSessionState();
  const { saved, recordWrite, reload, comment, setComment } = useDraft();
  const latest = useRef(draft);
  useLayoutEffect(() => {
    latest.current = draft;
  }, [draft]);
  const [result, setResult] = useState<CheckResult>();
  if (result && !result.late && result.snapshot !== draft && draft?.text === draft?.buffer)
    setResult(draft ? remainingErrors(result, draft) : undefined);
  const [operation, setOperation] = useState<'check' | 'save'>();
  const checking = operation !== undefined;
  const saving = operation === 'save';
  const request = useRef<AbortController | null>(null);
  useLayoutEffect(() => {
    setOperation(undefined);
    setResult(undefined);
    return () => {
      request.current?.abort();
      request.current = null;
    };
  }, [draft?.base, version]);
  async function check(snapshot: Draft, save = false) {
    if (request.current) return;
    const { base, text } = snapshot;
    clearFailure('/api/v1/reports' + (base.id ? '/' + base.id : ''));
    clearFailure('/api/v1/reports' + (base.id ? '/' + base.id : '') + '/validate');
    const nodes = atPointer(parseSource(text), '/nodes')?.children ?? [];
    const fields = nodes.map(luaOutputConflict).filter((field) => field !== undefined);
    if (fields.length) {
      setResult({
        snapshot,
        late: false,
        failure: {
          message: 'Исправьте имена выходных таблиц.',
          fields: fields.slice(0, 100),
          truncated: fields.length > 100,
        },
      });
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setOperation(save ? 'save' : 'check');
    setResult(undefined);
    try {
      const failure = await validate(base.id, text, controller.signal, snapshot.connectionDraft);
      if (controller.signal.aborted) return;
      if (failure || !save) {
        if (base.id && failure?.status === 404) reload();
        setResult({ snapshot, failure, late: save && snapshot !== latest.current });
        return;
      }
      if (snapshot !== latest.current) {
        setResult({ snapshot, late: true, failure: null });
        return;
      }
      recordWrite('unknown');
      const accepted = await write(snapshot, comment, controller.signal);
      if (controller.signal.aborted) return;
      recordWrite('saved');
      setComment('');
      saved(snapshot, accepted);
    } catch (e) {
      if (controller.signal.aborted) return;
      const failure =
        e && typeof e === 'object' && 'fields' in e
          ? (e as ReturnType<typeof apiError>)
          : apiError({ error: e });
      if (save && failure.status && failure.status >= 400 && failure.status < 500)
        recordWrite('rejected');
      let message = failure.message;
      if (failure.status === 429 && Number(failure.retryAfter) > 0)
        message = 'Слишком много запросов. Повторите через ' + failure.retryAfter + ' с.';
      else if (failure.error === 'report_name_conflict')
        message =
          'Имя занято. Регистр не учитывается, имена архивных и удалённых отчётов остаются занятыми.';
      else if (failure.status === 428 || failure.error === 'version_conflict') {
        message = 'Сравните изменения с актуальной версией и перенесите свои правки.';
        reload();
      } else if (base.id && failure.status === 404) reload();
      else if (!failure.status || failure.status >= 500) {
        if (base.id) reload();
        else
          message += ' ' + (await checkCreatedName(inspect(snapshot.text).name, controller.signal));
      }
      if (!controller.signal.aborted)
        setResult({
          snapshot,
          late: snapshot !== latest.current,
          failure: {
            ...failure,
            message,
            fields: failure.fields.slice(0, 100),
            truncated: failure.truncated || failure.fields.length > 100,
          },
        });
    } finally {
      if (!controller.signal.aborted) {
        request.current = null;
        setOperation(undefined);
      }
    }
  }

  return {
    comment,
    setComment,
    saving,
    checking,
    check,
    current: result?.snapshot === draft ? result : undefined,
    late: result?.late ? result : undefined,
  };
}
