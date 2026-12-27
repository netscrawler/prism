import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { checkCreatedName } from '../../../entities/report';
import { inspect, loadBase } from '../../../entities/report-draft';
import {
  getDictionaries,
  getComponents,
  readError,
  fieldSummary,
  apiError,
  archiveReport,
  copyReport,
  deleteReport,
  restoreReport,
  type ReportListFull,
} from '../../../shared/api';
import dialog from '../../../shared/ui/Confirm.module.css';
import styles from './Catalog.module.css';

async function replacements(text: string, id: string, signal: AbortSignal) {
  const nodes: { id: string; component: string; connection?: string }[] =
    JSON.parse(text).nodes ?? [];
  const local = new Map<string, typeof nodes>();
  for (const node of nodes) {
    const key = node.connection;
    if (typeof key === 'string' && key.startsWith('@report:'))
      local.set(key, [...(local.get(key) ?? []), node]);
  }
  if (!local.size) return [];
  const [dictionary, catalog] = await Promise.all([
    getDictionaries({ signal, headers: { 'X-Report-ID': id } }),
    getComponents({ signal }),
  ]);
  if (!dictionary.data) throw readError(dictionary);
  if (!catalog.data) throw readError(catalog);
  const { connections } = dictionary.data;
  const components = catalog.data;
  return Array.from(local, ([key, uses]) => {
    const current = connections.find((c) => c.name === key);
    const choices = connections.filter(
      (c) =>
        c.scope !== 'report' &&
        uses.every((node) =>
          components.find((v) => v.name === node.component)?.connection.kinds.includes(c.kind),
        ),
    );
    return {
      key,
      label: [current?.display_name, uses.map((n) => n.id).join(', ')].filter(Boolean).join(' · '),
      choices,
    };
  });
}

const effects = {
  Копировать:
    'Копия будет выключена и доступна только вам и администраторам, без ссылок, запусков и прежних версий. Общие зависимости останутся общими.',
  Архивировать:
    'Отчёт будет скрыт от зрителей. Расписание выключится, ожидающие запуски отменятся, публичные ссылки отзовутся навсегда.',
  Восстановить:
    'После проверки зависимостей отчёт вернётся выключенным с прежними группами. Отозванные ссылки не восстановятся.',
  'Удалить навсегда':
    'Все версии будут удалены без возможности восстановления. Журнал запусков сохранится, имя останется занятым навсегда.',
};

export type Selection = { row: ReportListFull; action: keyof typeof effects };
type Failure = ReturnType<typeof apiError>;

function explanation(failure: Failure) {
  if (failure.error === 'run_in_progress') return 'Дождитесь завершения запуска.';
  if (failure.error === 'version_conflict' || failure.status === 428)
    return 'Отчёт изменился. Проверьте новую ревизию и подтвердите действие ещё раз.';
  if (failure.status === 422) return 'Проверьте поля и доступность зависимостей.';
  if (failure.status === 429 && Number(failure.retryAfter) > 0)
    return 'Повторите через ' + failure.retryAfter + ' с.';
  return failure.message;
}

export function Lifecycle({
  selection: { row, action },
  initial,
  rememberCopy,
  close,
}: {
  selection: Selection;
  initial?: { name: string; comment: string };
  rememberCopy: (name: string, comment: string) => void;
  close: (message?: string, copyId?: string) => void;
}) {
  const nameInput = useRef<HTMLInputElement>(null);
  const [conflict, setConflict] = useState(false);
  const cancel = useRef<HTMLButtonElement>(null);
  const element = useRef<HTMLDialogElement>(null);
  const [name, setName] = useState(initial?.name ?? '');
  const [selected, select] = useState<Record<string, string>>({});
  const [comment, setComment] = useState(initial?.comment ?? '');
  const [failure, setFailure] = useState<Failure>();
  const [pending, setPending] = useState(false);
  const copy = action === 'Копировать';
  const dangerous = action === 'Архивировать' || action === 'Удалить навсегда';
  const { id } = row;
  const source = useQuery({
    queryKey: ['report-action', id, action],
    queryFn: async ({ signal }) => {
      const base = await loadBase(id, signal);
      const report = inspect(base.text);
      if (action === 'Удалить навсегда' && !base.actions?.manage)
        throw Object.assign(new Error('Объект недоступен.'), { status: 404 });
      if (base.archived !== row.archived || report.name !== row.name || !base.etag)
        throw new Error('Состояние отчёта изменилось. Обновите список.');
      return {
        replacements: copy ? await replacements(base.text, id, signal) : [],
        etag: base.etag,
        revision: base.revision,
        title: report.title,
        active: base.active,
      };
    },
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const current = source.data;
  const incomplete = current?.replacements.some(
    ({ key, choices }) => !choices.some((c) => c.name === selected[key]),
  );
  useLayoutEffect(() => {
    const error = source.error;
    if (error && 'status' in error && (error.status === 404 || error.status === 403))
      close(error.message);
  }, [source.error, close]);
  useLayoutEffect(() => {
    const node = element.current;
    node?.showModal();
    cancel.current?.focus();
    return () => node?.close();
  }, []);

  async function submit() {
    if (!current || incomplete || pending || source.isFetching || source.error) return;
    const options = { path: { id }, headers: { 'If-Match': current.etag } };
    setFailure(undefined);
    setConflict(false);
    setPending(true);
    const commands = {
      Копировать: () =>
        copyReport({
          ...options,
          body: {
            name,
            comment: comment || undefined,
            connection_replacements: current.replacements.length
              ? Object.fromEntries(current.replacements.map(({ key }) => [key, selected[key]!]))
              : undefined,
          },
        }),
      Архивировать: () => archiveReport({ ...options, body: {} }),
      Восстановить: () => restoreReport({ ...options, body: {} }),
      'Удалить навсегда': () => deleteReport({ ...options, body: { confirm: true } }),
    };
    const result = await commands[action]();
    if (!element.current) return;
    if (!result.response?.ok) {
      const detail = apiError(result);
      if (detail.status === 404 || (detail.status === 403 && detail.error !== 'csrf_failed'))
        return close(detail.message);
      if (copy && detail.error === 'report_name_conflict') {
        setPending(false);
        if (nameInput.current?.value === name) {
          setConflict(true);
          nameInput.current.focus();
        }
        return;
      }
      if (copy && (!detail.status || detail.status >= 500))
        detail.message += ' Имя «' + name + '». ' + (await checkCreatedName(name));
      if (!element.current) return;
      setFailure(detail);
      if (result.response?.status !== 401 && result.response?.status !== 403)
        await source.refetch();
      setPending(false);
      return;
    }
    if (copy) {
      const copyId = result.response.status === 201 && result.data ? result.data.id : undefined;
      close('Копия «' + name + '» создана в обычном каталоге.', copyId);
    } else if (action === 'Архивировать') close('Отчёт «' + row.name + '» перенесён в архив.');
    else if (action === 'Восстановить') close('Отчёт «' + row.name + '» восстановлен и выключен.');
    else close('Отчёт «' + row.name + '» удалён. Имя остаётся занятым.');
  }

  return (
    <dialog
      ref={element}
      className={dialog.dialog}
      aria-labelledby="operation"
      aria-describedby="effect"
      onCancel={(event) => {
        event.preventDefault();
        if (!pending) close();
      }}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <h3 id="operation">
          {action} отчёт «{row.name}»?
        </h3>
        <div className={styles.body}>
          {source.isFetching ? (
            <p role="status">Проверяем ревизию…</p>
          ) : source.error ? (
            <>
              <p role="alert">{source.error.message}</p>
              <button type="button" onClick={() => void source.refetch()}>
                Повторить проверку
              </button>
            </>
          ) : (
            current && (
              <p>
                {current.title} · Ревизия {current.revision} ·{' '}
                {row.archived ? 'В архиве' : current.active ? 'Активен' : 'Выключен'}
              </p>
            )
          )}
          <p id="effect">{effects[action]}</p>
          {copy && (
            <>
              <label>
                Имя копии (техническое, обязательно)
                <input
                  ref={nameInput}
                  aria-invalid={conflict}
                  aria-describedby={conflict ? 'copy-conflict copy-hint' : 'copy-hint'}
                  required
                  pattern="[A-Za-z0-9_.\-]+"
                  maxLength={64}
                  value={name}
                  onChange={(event) => {
                    setConflict(false);
                    setName(event.target.value);
                    rememberCopy(event.target.value, comment);
                  }}
                />
              </label>
              {conflict && (
                <span role="alert" id="copy-conflict">
                  Имя занято. Выберите другое.
                </span>
              )}
              <p id="copy-hint">
                1–64 символа. Латинские буквы, цифры, точка, дефис и подчёркивание. Например,{' '}
                <code>sales_2026</code>. Регистр не учитывается. Имена в архиве и после удаления
                остаются занятыми.
              </p>
              <label>
                Комментарий
                <input
                  maxLength={1000}
                  value={comment}
                  onChange={(event) => {
                    setComment(event.target.value);
                    rememberCopy(name, event.target.value);
                  }}
                  readOnly={pending}
                />
              </label>
              {!!current?.replacements.length && (
                <p>Локальные подключения останутся в оригинале. Выберите замену для каждого.</p>
              )}
              {current?.replacements.map(({ key, label, choices }) => (
                <label key={key}>
                  Замена для {label}
                  <select
                    required
                    disabled={pending || !choices.length}
                    value={choices.some((c) => c.name === selected[key]) ? selected[key] : ''}
                    onChange={(event) => select({ ...selected, [key]: event.target.value })}
                  >
                    <option value="">
                      {choices.length ? 'Выберите подключение' : 'Нет совместимых подключений'}
                    </option>
                    {choices.map((c) => (
                      <option key={c.name} value={c.name}>
                        {c.display_name ?? c.name} · {c.kind}
                      </option>
                    ))}
                  </select>
                </label>
              ))}
            </>
          )}
          {failure && (
            <div role="alert">
              {explanation(failure)}
              {failure.fields.map((field, i) => (
                <p key={i}>{fieldSummary(field)}</p>
              ))}
              {failure.dependencies.map((item, i) => (
                <p key={i}>
                  {item.type} {item.id}
                </p>
              ))}
              {failure.truncated && <p>Показаны не все ошибки.</p>}
            </div>
          )}
        </div>
        <div className={dialog.actions}>
          <button ref={cancel} type="button" disabled={pending} onClick={() => close()}>
            Отмена
          </button>
          <button
            type="submit"
            className={dangerous ? undefined : styles.primary}
            disabled={pending || incomplete || source.isFetching || !current || !!source.error}
          >
            {pending ? 'Выполняем…' : action}
          </button>
        </div>
      </form>
    </dialog>
  );
}
